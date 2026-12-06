package aws

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	latestImage      = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64"
	instanceAttempts = 60
	instanceWait     = 5 * time.Second
)

var (
	instanceTypes = map[string]string{"micro": "t4g.micro", "small": "t4g.small", "medium": "t4g.medium"}
	liveStates    = []types.InstanceStateName{types.InstanceStateNamePending, types.InstanceStateNameRunning, types.InstanceStateNameStopping, types.InstanceStateNameStopped}
	// fixedOptions only apply when the instance is created.
	fixedOptions = append([]string{"size", "image", "disk_gb", "key_name", "profile", "user_data"}, networkKeys...)
)

type SSMAPI interface {
	GetParameter(ctx context.Context, in *ssm.GetParameterInput, opts ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
}

func (c *clients) ssm() SSMAPI {
	return clientOf(c, "ssm", "", func(cfg awssdk.Config) SSMAPI { return ssm.NewFromConfig(cfg) })
}

type liveInstance struct {
	id, state, instanceType, image, zone, privateIP, publicIP, publicDNS, vpcID, subnetID string
	securityGroupIDs                                                                      []string
	createdByCloudgear                                                                    bool
}

func instanceType(options map[string]string) string {
	size, ok := options["size"]
	if !ok {
		size = "micro"
	}
	return instanceTypes[size]
}

func instanceOutputs(live *liveInstance) apply.Outputs {
	return apply.Out("instance_id", live.id, "vpc_id", live.vpcID, "subnet_id", live.subnetID, "security_group_ids", strings.Join(live.securityGroupIDs, ","),
		"image_id", live.image, "zone", live.zone, "private_ip", live.privateIP, "public_ip", live.publicIP, "public_dns", live.publicDNS)
}

func fromAPI(instance types.Instance) *liveInstance {
	live := &liveInstance{
		id: awssdk.ToString(instance.InstanceId), instanceType: string(instance.InstanceType), image: awssdk.ToString(instance.ImageId),
		privateIP: awssdk.ToString(instance.PrivateIpAddress), publicIP: awssdk.ToString(instance.PublicIpAddress), publicDNS: awssdk.ToString(instance.PublicDnsName),
		vpcID: awssdk.ToString(instance.VpcId), subnetID: awssdk.ToString(instance.SubnetId),
	}
	if instance.State != nil {
		live.state = string(instance.State.Name)
	}
	if instance.Placement != nil {
		live.zone = awssdk.ToString(instance.Placement.AvailabilityZone)
	}
	for _, group := range instance.SecurityGroups {
		live.securityGroupIDs = append(live.securityGroupIDs, awssdk.ToString(group.GroupId))
	}
	for _, tag := range instance.Tags {
		if awssdk.ToString(tag.Key) == TagPrefix+"managed-by" && awssdk.ToString(tag.Value) == "cloudgear" {
			live.createdByCloudgear = true
		}
	}
	return live
}

func instanceDifferences(live *liveInstance, options map[string]string) []string {
	var out []string
	if live.instanceType != "" && live.instanceType != instanceType(options) {
		out = append(out, fmt.Sprintf("type is %s (config: %s)", live.instanceType, instanceType(options)))
	}
	if image := options["image"]; image != "" && live.image != "" && live.image != image {
		out = append(out, fmt.Sprintf("image is %s (config: %s)", live.image, image))
	}
	return out
}

type instanceDriver struct{ c *clients }

func (d instanceDriver) Protect(current state.Entry) string {
	if destroyAllowed(current) {
		return ""
	}
	return fmt.Sprintf(`Refusing to terminate instance "%s": its disk is deleted with it. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d instanceDriver) findByName(ctx context.Context, name string) (*liveInstance, error) {
	states := make([]string, len(liveStates))
	for i, s := range liveStates {
		states[i] = string(s)
	}
	out, err := d.c.ec2().DescribeInstances(ctx, &ec2.DescribeInstancesInput{Filters: []types.Filter{
		{Name: awssdk.String("tag:Name"), Values: []string{name}}, {Name: awssdk.String("instance-state-name"), Values: states},
	}})
	if err != nil {
		return nil, err
	}
	var found []*liveInstance
	for _, reservation := range out.Reservations {
		for _, instance := range reservation.Instances {
			found = append(found, fromAPI(instance))
		}
	}
	if len(found) > 1 {
		ids := make([]string, len(found))
		for i, f := range found {
			ids[i] = f.id
		}
		return nil, fmt.Errorf(`%d instances are named "%s" (%s); rename or terminate the extras so cloudgear knows which one to manage`, len(found), name, strings.Join(ids, ", "))
	}
	if len(found) == 0 {
		return nil, nil
	}
	return found[0], nil
}

func (d instanceDriver) findByID(ctx context.Context, id string) (*liveInstance, error) {
	out, err := d.c.ec2().DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{id}})
	if err != nil {
		if isCode(err, "InvalidInstanceID.NotFound") {
			return nil, nil
		}
		return nil, err
	}
	for _, reservation := range out.Reservations {
		if len(reservation.Instances) > 0 {
			return fromAPI(reservation.Instances[0]), nil
		}
	}
	return nil, nil
}

func (d instanceDriver) waitFor(ctx context.Context, id, wanted string) (*liveInstance, error) {
	for attempt := 0; attempt < instanceAttempts; attempt++ {
		live, err := d.findByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if wanted == "terminated" && (live == nil || live.state == "terminated") {
			return live, nil
		}
		if wanted == "running" {
			// EC2 can take a few seconds to show an instance that was just started.
			if live == nil && attempt < 12 {
				if err := d.c.sleep(ctx, instanceWait); err != nil {
					return nil, err
				}
				continue
			}
			if live == nil || live.state == "terminated" || live.state == "shutting-down" {
				state := "gone"
				if live != nil {
					state = live.state
				}
				return nil, fmt.Errorf("Instance %s ended up %s while starting; check the console for the reason", id, state)
			}
			if live.state == "running" {
				return live, nil
			}
		}
		if err := d.c.sleep(ctx, instanceWait); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("Instance %s is still not %s after %d minutes; run apply again", id, wanted, int(instanceAttempts*instanceWait/time.Minute))
}

func (d instanceDriver) imageFor(ctx context.Context, options map[string]string) (string, error) {
	if image := options["image"]; image != "" {
		return image, nil
	}
	out, err := d.c.ssm().GetParameter(ctx, &ssm.GetParameterInput{Name: awssdk.String(latestImage)})
	if err != nil {
		return "", err
	}
	if out.Parameter == nil || awssdk.ToString(out.Parameter.Value) == "" {
		return "", fmt.Errorf("Could not find the latest Amazon Linux image in %s; name one with the image option", d.c.region)
	}
	return *out.Parameter.Value, nil
}

func (d instanceDriver) start(ctx context.Context, entry plan.DesiredEntry, options map[string]string, network *ResolvedNetwork) (string, error) {
	name := entry.PhysicalName
	api := d.c.ec2()
	imageID, err := d.imageFor(ctx, options)
	if err != nil {
		return "", err
	}
	var blockDevices []types.BlockDeviceMapping
	if options["disk_gb"] != "" {
		out, err := api.DescribeImages(ctx, &ec2.DescribeImagesInput{ImageIds: []string{imageID}})
		if err != nil {
			return "", err
		}
		if len(out.Images) == 0 || awssdk.ToString(out.Images[0].RootDeviceName) == "" {
			return "", fmt.Errorf("Image %s has no root device to size; leave diskGb out", imageID)
		}
		size, _ := strconv.Atoi(options["disk_gb"])
		blockDevices = []types.BlockDeviceMapping{{DeviceName: out.Images[0].RootDeviceName, Ebs: &types.EbsBlockDevice{
			VolumeSize: awssdk.Int32(int32(size)), VolumeType: types.VolumeTypeGp3, DeleteOnTermination: awssdk.Bool(true), Encrypted: awssdk.Bool(true),
		}}}
	}
	// The Name tag is how the instance is found again, so no other tag may use it.
	tags := []types.Tag{{Key: awssdk.String("Name"), Value: &name}}
	if d.c.tagger != nil {
		for _, tag := range d.c.tagger(entry.Name) {
			if tag.Key != "Name" {
				tags = append(tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
			}
		}
	}
	// Not every zone offers every type; the next subnet is tried when one does not.
	lastError := errors.New("The network has no subnet to start the instance in")
	for _, subnetID := range network.SubnetIDs {
		input := &ec2.RunInstancesInput{
			ImageId: &imageID, InstanceType: types.InstanceType(instanceType(optionMap(entry.Spec))), MinCount: awssdk.Int32(1), MaxCount: awssdk.Int32(1),
			SubnetId: awssdk.String(subnetID), SecurityGroupIds: network.SecurityGroupIDs,
			MetadataOptions:     &types.InstanceMetadataOptionsRequest{HttpTokens: types.HttpTokensStateRequired},
			TagSpecifications:   []types.TagSpecification{{ResourceType: types.ResourceTypeInstance, Tags: tags}, {ResourceType: types.ResourceTypeVolume, Tags: tags}},
			BlockDeviceMappings: blockDevices,
		}
		if v := options["key_name"]; v != "" {
			input.KeyName = &v
		}
		if v := options["profile"]; v != "" {
			input.IamInstanceProfile = &types.IamInstanceProfileSpecification{Name: &v}
		}
		if v := options["user_data"]; v != "" {
			input.UserData = awssdk.String(base64.StdEncoding.EncodeToString([]byte(v)))
		}
		started, err := api.RunInstances(ctx, input)
		if err == nil && (len(started.Instances) == 0 || awssdk.ToString(started.Instances[0].InstanceId) == "") {
			err = fmt.Errorf(`Starting instance "%s" returned no instance`, name)
		}
		if err == nil {
			id := awssdk.ToString(started.Instances[0].InstanceId)
			d.c.logf(fmt.Sprintf("started instance %s (%s)", name, id))
			return id, nil
		}
		if !isCode(err, "Unsupported", "InsufficientInstanceCapacity") {
			return "", err
		}
		lastError = err
	}
	return "", lastError
}

// ensure starts or adopts the instance; current is set when cloudgear already manages it.
func (d instanceDriver) ensure(ctx context.Context, entry plan.DesiredEntry, current *state.Entry) (apply.Outputs, error) {
	name := entry.PhysicalName
	options := optionMap(entry.Spec)
	// Looked up first so a wrong network fails before anything is created.
	network, err := d.c.networkOf(ctx, networkOptions(options))
	if err != nil {
		return nil, err
	}
	if network == nil {
		return nil, fmt.Errorf(`Instance "%s" has no network; this is a bug in the generated config`, entry.Name)
	}
	recorded := ""
	if current != nil {
		recorded = specString(current.Outputs, "instance_id")
	}
	var live *liveInstance
	if recorded != "" {
		live, err = d.findByID(ctx, recorded)
	} else {
		live, err = d.findByName(ctx, name)
	}
	if err != nil {
		return nil, err
	}
	if recorded != "" && (live == nil || live.state == "terminated") {
		return nil, fmt.Errorf(`Instance "%s" (%s) no longer exists; remove its entry from .cloudgear/state.json to start a new one`, name, recorded)
	}
	if live != nil {
		if recorded == "" && !live.createdByCloudgear {
			return nil, fmt.Errorf("An instance named \"%s\" (%s) exists that cloudgear did not start; run `cloudgear import` to adopt it, or use another name", name, live.id)
		}
		if problems := instanceDifferences(live, options); len(problems) > 0 {
			return nil, fmt.Errorf(`Instance "%s" already exists but its %s; AWS cannot change that without replacing it, so use a new name`, name, strings.Join(problems, " and "))
		}
		d.c.logf("adopted existing instance " + name)
		// Stopped on purpose; cloudgear does not start it.
		if live.state == "stopped" || live.state == "stopping" {
			d.c.logf(fmt.Sprintf("instance %s is %s; leaving it as it is", name, live.state))
			return instanceOutputs(live), nil
		}
	} else {
		id, err := d.start(ctx, entry, options, network)
		if err != nil {
			return nil, err
		}
		live = &liveInstance{id: id, state: "pending", createdByCloudgear: true}
	}
	running, err := d.waitFor(ctx, live.id, "running")
	if err != nil {
		return nil, err
	}
	return instanceOutputs(running), nil
}

func (d instanceDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry, nil)
}

func (d instanceDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	before, after := optionMap(current.Spec), optionMap(entry.Spec)
	// An imported entry records no options until its first apply.
	if hasKey(current.Spec, "options") {
		var changed []string
		for _, key := range fixedOptions {
			x, hadX := before[key]
			y, hadY := after[key]
			if x != y || hadX != hadY {
				changed = append(changed, key)
			}
		}
		if len(changed) > 0 {
			return nil, fmt.Errorf(`Instance "%s": %s only apply when an instance is created; use a new name to replace it`, entry.PhysicalName, strings.Join(changed, ", "))
		}
	}
	return d.ensure(ctx, entry, &current)
}

func (d instanceDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return errors.New(reason)
	}
	var live *liveInstance
	var err error
	if id := specString(current.Outputs, "instance_id"); id != "" {
		live, err = d.findByID(ctx, id)
	} else {
		live, err = d.findByName(ctx, current.PhysicalName)
	}
	if err != nil {
		return err
	}
	if live == nil || live.state == "terminated" {
		return nil
	}
	if live.state != "shutting-down" {
		if _, err := d.c.ec2().TerminateInstances(ctx, &ec2.TerminateInstancesInput{InstanceIds: []string{live.id}}); err != nil && !isCode(err, "InvalidInstanceID.NotFound") {
			return err
		}
		d.c.logf(fmt.Sprintf("terminating instance %s (%s)", current.PhysicalName, live.id))
	}
	_, err = d.waitFor(ctx, live.id, "terminated")
	return err
}
