package aws

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/elaous/cloudgear/cli/internal/config"
)

func init() {
	networkResolver = func(ctx context.Context, c *clients, options []config.KV) (*ResolvedNetwork, error) {
		values := map[string]string{}
		for _, kv := range options {
			values[kv.Key] = kv.Value
		}
		return c.networkOf(ctx, values)
	}
}

type EC2API interface {
	DescribeVpcs(ctx context.Context, in *ec2.DescribeVpcsInput, opts ...func(*ec2.Options)) (*ec2.DescribeVpcsOutput, error)
	DescribeSubnets(ctx context.Context, in *ec2.DescribeSubnetsInput, opts ...func(*ec2.Options)) (*ec2.DescribeSubnetsOutput, error)
	DescribeSecurityGroups(ctx context.Context, in *ec2.DescribeSecurityGroupsInput, opts ...func(*ec2.Options)) (*ec2.DescribeSecurityGroupsOutput, error)
	DescribeInstances(ctx context.Context, in *ec2.DescribeInstancesInput, opts ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)
	DescribeImages(ctx context.Context, in *ec2.DescribeImagesInput, opts ...func(*ec2.Options)) (*ec2.DescribeImagesOutput, error)
	RunInstances(ctx context.Context, in *ec2.RunInstancesInput, opts ...func(*ec2.Options)) (*ec2.RunInstancesOutput, error)
	TerminateInstances(ctx context.Context, in *ec2.TerminateInstancesInput, opts ...func(*ec2.Options)) (*ec2.TerminateInstancesOutput, error)
}

func (c *clients) ec2() EC2API {
	return clientOf(c, "ec2", "", func(cfg awssdk.Config) EC2API { return ec2.NewFromConfig(cfg) })
}

// networkKeys are the option keys a network is stored under, on functions and on caches.
var networkKeys = []string{"vpc", "subnets", "security_groups"}

// networkOptions picks the network options out of an option map.
func networkOptions(options map[string]string) map[string]string {
	out := map[string]string{}
	for _, key := range networkKeys {
		if value, ok := options[key]; ok {
			out[key] = value
		}
	}
	return out
}

var ordinaryZone = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d[a-z]$`)

func startsWithCode(err error, prefix string) bool { return strings.HasPrefix(errCode(err), prefix) }

// networkOf looks the VPC up so a wrong id fails before anything is created. Nil when no vpc is set.
func (c *clients) networkOf(ctx context.Context, options map[string]string) (*ResolvedNetwork, error) {
	wanted := options["vpc"]
	if wanted == "" {
		return nil, nil
	}
	api := c.ec2()
	vpcInput := &ec2.DescribeVpcsInput{VpcIds: []string{wanted}}
	if wanted == "default" {
		vpcInput = &ec2.DescribeVpcsInput{Filters: []types.Filter{{Name: awssdk.String("is-default"), Values: []string{"true"}}}}
	}
	var vpcs []types.Vpc
	out, err := api.DescribeVpcs(ctx, vpcInput)
	if err != nil {
		if !startsWithCode(err, "InvalidVpcID") {
			return nil, err
		}
	} else {
		vpcs = out.Vpcs
	}
	if len(vpcs) == 0 || awssdk.ToString(vpcs[0].VpcId) == "" {
		if wanted == "default" {
			return nil, fmt.Errorf(`There is no default VPC in %s; declare new Network("aws", { vpc: "vpc-..." }) and pass it as the network`, c.region)
		}
		return nil, fmt.Errorf("VPC %s was not found in %s", wanted, c.region)
	}
	vpcID := awssdk.ToString(vpcs[0].VpcId)

	subnetIDs, err := c.subnetsOf(ctx, api, vpcID, options)
	if err != nil {
		return nil, err
	}
	groupIDs, err := c.securityGroupsOf(ctx, api, vpcID, options)
	if err != nil {
		return nil, err
	}
	return &ResolvedNetwork{VPCID: vpcID, SubnetIDs: subnetIDs, SecurityGroupIDs: groupIDs}, nil
}

func (c *clients) subnetsOf(ctx context.Context, api EC2API, vpcID string, options map[string]string) ([]string, error) {
	given, hasGiven := options["subnets"]
	var givenIDs []string
	input := &ec2.DescribeSubnetsInput{Filters: []types.Filter{{Name: awssdk.String("vpc-id"), Values: []string{vpcID}}}}
	if hasGiven {
		givenIDs = strings.Split(given, ",")
		input.SubnetIds = givenIDs
	}
	out, err := api.DescribeSubnets(ctx, input)
	if err != nil {
		if !hasGiven || !startsWithCode(err, "InvalidSubnetID") {
			return nil, err
		}
		return nil, fmt.Errorf("Subnets %s were not found in VPC %s", strings.Join(givenIDs, ", "), vpcID)
	}
	subnets := out.Subnets
	var missing []string
	for _, id := range givenIDs {
		found := false
		for _, subnet := range subnets {
			found = found || awssdk.ToString(subnet.SubnetId) == id
		}
		if !found {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("Subnets %s are not in VPC %s", strings.Join(missing, ", "), vpcID)
	}

	// Without a choice: ordinary availability zones only, one subnet each, the one with the most free addresses.
	var usable []types.Subnet
	for _, subnet := range subnets {
		if subnet.State != types.SubnetStatePending && !awssdk.ToBool(subnet.Ipv6Native) && ordinaryZone.MatchString(awssdk.ToString(subnet.AvailabilityZone)) {
			usable = append(usable, subnet)
		}
	}
	sort.SliceStable(usable, func(i, j int) bool {
		x, y := awssdk.ToInt32(usable[i].AvailableIpAddressCount), awssdk.ToInt32(usable[j].AvailableIpAddressCount)
		if x != y {
			return x > y
		}
		return awssdk.ToString(usable[i].SubnetId) < awssdk.ToString(usable[j].SubnetId)
	})
	perZone := map[string]bool{}
	var chosen []string
	for _, subnet := range usable {
		zone := awssdk.ToString(subnet.AvailabilityZone)
		if !perZone[zone] {
			perZone[zone] = true
			chosen = append(chosen, awssdk.ToString(subnet.SubnetId))
		}
	}
	sort.Strings(chosen)
	ids := chosen
	if hasGiven {
		ids = append([]string{}, givenIDs...)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("VPC %s has no subnet that can be used; name subnets with the network's subnets option", vpcID)
	}
	if !hasGiven {
		c.logf(fmt.Sprintf("using subnets %s of %s; name subnets in the network to choose others", strings.Join(ids, ", "), vpcID))
	}
	return ids, nil
}

func (c *clients) securityGroupsOf(ctx context.Context, api EC2API, vpcID string, options map[string]string) ([]string, error) {
	given, hasGiven := options["security_groups"]
	var groups []string
	filters := []types.Filter{{Name: awssdk.String("vpc-id"), Values: []string{vpcID}}}
	if hasGiven {
		groups = strings.Split(given, ",")
		filters = append(filters, types.Filter{Name: awssdk.String("group-id"), Values: groups})
	} else {
		filters = append(filters, types.Filter{Name: awssdk.String("group-name"), Values: []string{"default"}})
	}
	out, err := api.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: filters})
	if err != nil {
		if !hasGiven || !startsWithCode(err, "InvalidGroup") {
			return nil, err
		}
		return nil, fmt.Errorf("Security groups %s were not found in VPC %s", strings.Join(groups, ", "), vpcID)
	}
	var found []string
	for _, group := range out.SecurityGroups {
		found = append(found, awssdk.ToString(group.GroupId))
	}
	if hasGiven {
		var missing []string
		for _, id := range groups {
			if !contains(found, id) {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("Security groups %s are not in VPC %s", strings.Join(missing, ", "), vpcID)
		}
		return append([]string{}, groups...), nil
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("VPC %s has no default security group; pass securityGroups", vpcID)
	}
	return found, nil
}
