package aws

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/aws/aws-sdk-go-v2/service/rds/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	rdsAttempts           = 80
	rdsWait               = 30 * time.Second
	rdsDefaultPgVersion   = "16"
	rdsStorageGiB         = 20
	rdsMaxStorageGiB      = 100
	rdsBackupRetentionDay = 7
	rdsMasterUsername     = "cloudgear"
	rdsModifyAttempts     = 12
	rdsModifyWait         = 10 * time.Second
	rdsGroupAttempts      = 20
)

var (
	rdsClasses      = map[string]string{"micro": "db.t4g.micro", "small": "db.t4g.small", "medium": "db.t4g.medium"}
	rdsFailedStates = map[string]bool{
		"failed": true, "incompatible-network": true, "incompatible-option-group": true, "incompatible-parameters": true,
		"incompatible-restore": true, "inaccessible-encryption-credentials": true, "restore-error": true,
	}
)

type RDSAPI interface {
	CreateDBInstance(ctx context.Context, in *rds.CreateDBInstanceInput, opts ...func(*rds.Options)) (*rds.CreateDBInstanceOutput, error)
	DescribeDBInstances(ctx context.Context, in *rds.DescribeDBInstancesInput, opts ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error)
	ModifyDBInstance(ctx context.Context, in *rds.ModifyDBInstanceInput, opts ...func(*rds.Options)) (*rds.ModifyDBInstanceOutput, error)
	DeleteDBInstance(ctx context.Context, in *rds.DeleteDBInstanceInput, opts ...func(*rds.Options)) (*rds.DeleteDBInstanceOutput, error)
	CreateDBSubnetGroup(ctx context.Context, in *rds.CreateDBSubnetGroupInput, opts ...func(*rds.Options)) (*rds.CreateDBSubnetGroupOutput, error)
	DeleteDBSubnetGroup(ctx context.Context, in *rds.DeleteDBSubnetGroupInput, opts ...func(*rds.Options)) (*rds.DeleteDBSubnetGroupOutput, error)
	DescribeDBSubnetGroups(ctx context.Context, in *rds.DescribeDBSubnetGroupsInput, opts ...func(*rds.Options)) (*rds.DescribeDBSubnetGroupsOutput, error)
	ListTagsForResource(ctx context.Context, in *rds.ListTagsForResourceInput, opts ...func(*rds.Options)) (*rds.ListTagsForResourceOutput, error)
}

func (c *clients) rds() RDSAPI {
	return clientOf(c, "rds", "", func(cfg awssdk.Config) RDSAPI { return rds.NewFromConfig(cfg) })
}

type rdsWanted struct {
	version, class string
	versionSet     bool
	allowDestroy   bool
}

func rdsWantedOf(options map[string]string) rdsWanted {
	w := rdsWanted{version: options["pg_version"], versionSet: options["pg_version"] != "", class: rdsClasses["micro"], allowDestroy: options["allow_destroy"] == "true"}
	if w.version == "" {
		w.version = rdsDefaultPgVersion
	}
	if class, ok := rdsClasses[options["size"]]; ok {
		w.class = class
	}
	return w
}

func majorOf(version string) string { return strings.SplitN(version, ".", 2)[0] }

func rdsTags(c *clients, name string) []types.Tag {
	if c.tagger == nil {
		return nil
	}
	var tags []types.Tag
	for _, tag := range c.tagger(name) {
		tags = append(tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
	}
	return tags
}

// liveNetwork prefers the instance's own network over fallback.
func liveNetwork(db *types.DBInstance, fallback *ResolvedNetwork) *ResolvedNetwork {
	out := &ResolvedNetwork{}
	if fallback != nil {
		*out = *fallback
	}
	if group := db.DBSubnetGroup; group != nil {
		if group.VpcId != nil {
			out.VPCID = *group.VpcId
		}
		if len(group.Subnets) > 0 {
			out.SubnetIDs = nil
			for _, subnet := range group.Subnets {
				out.SubnetIDs = append(out.SubnetIDs, awssdk.ToString(subnet.SubnetIdentifier))
			}
			sort.Strings(out.SubnetIDs)
		}
	}
	if len(db.VpcSecurityGroups) > 0 {
		out.SecurityGroupIDs = nil
		for _, group := range db.VpcSecurityGroups {
			out.SecurityGroupIDs = append(out.SecurityGroupIDs, awssdk.ToString(group.VpcSecurityGroupId))
		}
		sort.Strings(out.SecurityGroupIDs)
	}
	return out
}

func rdsOutputs(id string, db *types.DBInstance, network *ResolvedNetwork) apply.Outputs {
	host, port := "", ""
	if db.Endpoint != nil {
		host = awssdk.ToString(db.Endpoint.Address)
		if db.Endpoint.Port != nil {
			port = strconv.Itoa(int(*db.Endpoint.Port))
		}
	}
	endpoint := ""
	if host != "" && port != "" {
		endpoint = host + ":" + port
	}
	secret := ""
	if db.MasterUserSecret != nil {
		secret = awssdk.ToString(db.MasterUserSecret.SecretArn)
	}
	out := apply.Out("id", id, "arn", awssdk.ToString(db.DBInstanceArn), "endpoint", endpoint, "host", host, "port", port,
		"engine_version", awssdk.ToString(db.EngineVersion), "master_secret_arn", secret)
	live := liveNetwork(db, network)
	return out.Set("vpc_id", jsonx.String(live.VPCID)).Set("subnet_ids", jsonx.String(strings.Join(live.SubnetIDs, ","))).Set("security_group_ids", jsonx.String(strings.Join(live.SecurityGroupIDs, ",")))
}

type rdsDriver struct{ c *clients }

func (d rdsDriver) Protect(current state.Entry) string {
	if destroyAllowed(current) {
		return ""
	}
	return fmt.Sprintf(`Refusing to delete database "%s": it holds data. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d rdsDriver) find(ctx context.Context, id string) (*types.DBInstance, error) {
	out, err := d.c.rds().DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: &id})
	if err != nil {
		if isCode(err, "DBInstanceNotFound") {
			return nil, nil
		}
		return nil, err
	}
	if len(out.DBInstances) == 0 {
		return nil, nil
	}
	return &out.DBInstances[0], nil
}

// available waits; the next apply resumes if it gives up.
func (d rdsDriver) available(ctx context.Context, id string) (*types.DBInstance, error) {
	for attempt := 0; attempt < rdsAttempts; attempt++ {
		db, err := d.find(ctx, id)
		if err != nil {
			return nil, err
		}
		if db == nil {
			return nil, fmt.Errorf(`Database "%s" disappeared while waiting for it`, id)
		}
		status := awssdk.ToString(db.DBInstanceStatus)
		if rdsFailedStates[status] {
			return nil, fmt.Errorf(`Database "%s" ended up %s; fix it in the console or delete it, then apply again`, id, status)
		}
		if status == "deleting" {
			return nil, fmt.Errorf(`Database "%s" is being deleted; run apply again once it is gone`, id)
		}
		if status == "available" && db.Endpoint != nil && awssdk.ToString(db.Endpoint.Address) != "" {
			return db, nil
		}
		if err := d.c.sleep(ctx, rdsWait); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf(`Database "%s" is still not available after %d minutes; run apply again`, id, int(rdsAttempts*rdsWait/time.Minute))
}

// modified waits until the change shows, not the old status.
func (d rdsDriver) modified(ctx context.Context, id string, want rdsWanted) error {
	for attempt := 0; attempt < rdsModifyAttempts; attempt++ {
		db, err := d.find(ctx, id)
		if err != nil || db == nil {
			return err
		}
		if awssdk.ToString(db.DBInstanceStatus) != "available" {
			return nil
		}
		pending := db.PendingModifiedValues != nil && (db.PendingModifiedValues.DBInstanceClass != nil || db.PendingModifiedValues.MultiAZ != nil)
		if !pending && awssdk.ToString(db.DBInstanceClass) == want.class && awssdk.ToBool(db.DeletionProtection) != want.allowDestroy {
			return nil
		}
		if err := d.c.sleep(ctx, rdsModifyWait); err != nil {
			return err
		}
	}
	return nil
}

func (d rdsDriver) gone(ctx context.Context, id string) error {
	for attempt := 0; attempt < rdsAttempts; attempt++ {
		db, err := d.find(ctx, id)
		if err != nil || db == nil {
			return err
		}
		if err := d.c.sleep(ctx, rdsWait); err != nil {
			return err
		}
	}
	return fmt.Errorf(`Database "%s" is still being deleted after %d minutes; run apply again`, id, int(rdsAttempts*rdsWait/time.Minute))
}

// rdsDifferences lists what cloudgear does not change in place.
func rdsDifferences(db *types.DBInstance, w rdsWanted, network *ResolvedNetwork) []string {
	var out []string
	if engine := awssdk.ToString(db.Engine); engine != "postgres" {
		out = append(out, fmt.Sprintf("it runs %s (config: postgres)", engine))
	}
	if have := majorOf(awssdk.ToString(db.EngineVersion)); w.versionSet && have != majorOf(w.version) {
		out = append(out, fmt.Sprintf("it runs Postgres %s (config: %s)", have, majorOf(w.version)))
	}
	live := liveNetwork(db, nil)
	if live.VPCID != "" && live.VPCID != network.VPCID {
		out = append(out, fmt.Sprintf("it runs in %s (config: %s)", live.VPCID, network.VPCID))
	}
	if len(live.SecurityGroupIDs) > 0 && !sameSet(live.SecurityGroupIDs, network.SecurityGroupIDs) {
		out = append(out, fmt.Sprintf("its security groups are %s (config: %s)", strings.Join(live.SecurityGroupIDs, ","), strings.Join(network.SecurityGroupIDs, ",")))
	}
	return out
}

func sameSet(a, b []string) bool {
	x, y := append([]string{}, a...), append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	return slices.Equal(x, y)
}

func (d rdsDriver) ownedInstance(db *types.DBInstance) bool {
	have := map[string]string{}
	for _, tag := range db.TagList {
		have[awssdk.ToString(tag.Key)] = awssdk.ToString(tag.Value)
	}
	return d.c.owned(have)
}

func (d rdsDriver) ownedGroup(ctx context.Context, name string) (bool, error) {
	api := d.c.rds()
	groups, err := api.DescribeDBSubnetGroups(ctx, &rds.DescribeDBSubnetGroupsInput{DBSubnetGroupName: &name})
	if err != nil {
		return false, ignoreCode(err, "DBSubnetGroupNotFoundFault")
	}
	if len(groups.DBSubnetGroups) == 0 {
		return true, nil
	}
	tags, err := api.ListTagsForResource(ctx, &rds.ListTagsForResourceInput{ResourceName: groups.DBSubnetGroups[0].DBSubnetGroupArn})
	if err != nil {
		return false, err
	}
	have := map[string]string{}
	for _, tag := range tags.TagList {
		have[awssdk.ToString(tag.Key)] = awssdk.ToString(tag.Value)
	}
	return d.c.owned(have), nil
}

// adopting takes over existing resources only if tagged by cloudgear.
func (d rdsDriver) ensure(ctx context.Context, entry plan.DesiredEntry, adopting bool) (apply.Outputs, error) {
	id := entry.PhysicalName
	options := optionMap(entry.Spec)
	want := rdsWantedOf(options)
	api := d.c.rds()
	network, err := d.c.networkOf(ctx, networkOptions(options))
	if err != nil {
		return nil, err
	}
	if network == nil {
		return nil, fmt.Errorf(`Database "%s" has no network; this is a bug in the generated config`, entry.Name)
	}
	found, err := d.find(ctx, id)
	if err != nil {
		return nil, err
	}
	created := false
	if found != nil {
		if adopting && !d.ownedInstance(found) {
			return nil, notOwned("Database", id)
		}
		if problems := rdsDifferences(found, want, network); len(problems) > 0 {
			return nil, fmt.Errorf(`Database "%s" already exists but %s; cloudgear does not change engines or networks in place, so migrate the data by hand and use a new name`, id, strings.Join(problems, " and "))
		}
		d.c.logf("adopted existing database " + id)
	} else {
		if err := d.create(ctx, entry, want, network, adopting); err != nil {
			return nil, err
		}
		created = true
	}
	fail := func(err error, outputs apply.Outputs) (apply.Outputs, error) {
		if created || outputs != nil {
			if outputs == nil {
				outputs = apply.Out("id", id)
			}
			return nil, &apply.PartialError{Cause: err, Outputs: outputs}
		}
		return nil, err
	}
	db, err := d.available(ctx, id)
	if err != nil {
		return fail(err, nil)
	}
	modify := &rds.ModifyDBInstanceInput{DBInstanceIdentifier: &id}
	changed := false
	if awssdk.ToString(db.DBInstanceClass) != want.class {
		modify.DBInstanceClass, changed = &want.class, true
	}
	if awssdk.ToBool(db.DeletionProtection) == want.allowDestroy {
		modify.DeletionProtection, changed = awssdk.Bool(!want.allowDestroy), true
	}
	if changed {
		modify.ApplyImmediately = awssdk.Bool(true)
		if _, err := api.ModifyDBInstance(ctx, modify); err != nil {
			return fail(err, rdsOutputs(id, db, network))
		}
		d.c.logf("updating database " + id)
		if err := d.modified(ctx, id, want); err != nil {
			return fail(err, rdsOutputs(id, db, network))
		}
		updated, err := d.available(ctx, id)
		if err != nil {
			return fail(err, rdsOutputs(id, db, network))
		}
		db = updated
	}
	return rdsOutputs(id, db, network), nil
}

func (d rdsDriver) create(ctx context.Context, entry plan.DesiredEntry, want rdsWanted, network *ResolvedNetwork, adopting bool) error {
	id := entry.PhysicalName
	api := d.c.rds()
	description := "cloudgear: " + entry.Name
	createdGroup := true
	if _, err := api.CreateDBSubnetGroup(ctx, &rds.CreateDBSubnetGroupInput{
		DBSubnetGroupName: &id, DBSubnetGroupDescription: &description, SubnetIds: network.SubnetIDs, Tags: rdsTags(d.c, entry.Name),
	}); err != nil {
		if !isCode(err, "DBSubnetGroupAlreadyExists") {
			return err
		}
		createdGroup = false
		if adopting {
			ours, err := d.ownedGroup(ctx, id)
			if err != nil {
				return err
			}
			if !ours {
				return notOwned("DB subnet group", id)
			}
		}
	}
	_, err := api.CreateDBInstance(ctx, &rds.CreateDBInstanceInput{
		DBInstanceIdentifier: &id, DBInstanceClass: &want.class, Engine: awssdk.String("postgres"), EngineVersion: &want.version,
		AllocatedStorage: awssdk.Int32(rdsStorageGiB), MaxAllocatedStorage: awssdk.Int32(rdsMaxStorageGiB), StorageType: awssdk.String("gp3"),
		StorageEncrypted: awssdk.Bool(true), MasterUsername: awssdk.String(rdsMasterUsername), ManageMasterUserPassword: awssdk.Bool(true),
		DBSubnetGroupName: &id, VpcSecurityGroupIds: network.SecurityGroupIDs, PubliclyAccessible: awssdk.Bool(false), MultiAZ: awssdk.Bool(false),
		BackupRetentionPeriod: awssdk.Int32(rdsBackupRetentionDay), DeletionProtection: awssdk.Bool(!want.allowDestroy),
		AutoMinorVersionUpgrade: awssdk.Bool(true), CopyTagsToSnapshot: awssdk.Bool(true), Tags: rdsTags(d.c, entry.Name),
	})
	if err == nil {
		d.c.logf(fmt.Sprintf("creating database %s; this takes several minutes", id))
		return nil
	}
	if createdGroup {
		// A cancel must not leave the new group behind.
		_, _ = api.DeleteDBSubnetGroup(context.WithoutCancel(ctx), &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: &id})
	}
	return err
}

func (d rdsDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry, true)
}

func (d rdsDriver) Update(ctx context.Context, entry plan.DesiredEntry, _ state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry, false)
}

func (d rdsDriver) setProtection(ctx context.Context, id string, on bool) error {
	_, err := d.c.rds().ModifyDBInstance(ctx, &rds.ModifyDBInstanceInput{DBInstanceIdentifier: &id, DeletionProtection: &on, ApplyImmediately: awssdk.Bool(true)})
	return ignoreCode(err, "DBInstanceNotFound")
}

func (d rdsDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return errors.New(reason)
	}
	id := current.PhysicalName
	api := d.c.rds()
	db, err := d.find(ctx, id)
	if err != nil {
		return err
	}
	if db != nil {
		status := awssdk.ToString(db.DBInstanceStatus)
		// A busy database refuses delete until it settles.
		if status != "deleting" && status != "available" && !rdsFailedStates[status] {
			if _, err := d.available(ctx, id); err != nil && ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if status != "deleting" {
			// A cancel between these calls would leave an unprotected database.
			call := context.WithoutCancel(ctx)
			dropped := awssdk.ToBool(db.DeletionProtection)
			if dropped {
				if err := d.setProtection(call, id, false); err != nil {
					return err
				}
			}
			snapshot := id + "-final-" + time.Now().UTC().Format("20060102-150405")
			if _, err := api.DeleteDBInstance(call, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: &id, SkipFinalSnapshot: awssdk.Bool(false), FinalDBSnapshotIdentifier: &snapshot, DeleteAutomatedBackups: awssdk.Bool(false)}); err != nil && !isCode(err, "DBInstanceNotFound") {
				if dropped {
					_ = d.setProtection(call, id, true)
				}
				return err
			}
			d.c.logf(fmt.Sprintf("deleting database %s; the final snapshot is %s", id, snapshot))
		}
		if err := d.gone(ctx, id); err != nil {
			return err
		}
	}
	// The group stays in use for a while after the instance.
	for attempt := 0; ; attempt++ {
		_, err := api.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: &id})
		if err == nil || isCode(err, "DBSubnetGroupNotFoundFault") {
			break
		}
		if !isCode(err, "InvalidDBSubnetGroupStateFault") {
			return err
		}
		if attempt >= rdsGroupAttempts {
			d.c.logf(fmt.Sprintf("left DB subnet group %s in place: it is still in use; delete it by hand", id))
			break
		}
		if err := d.c.sleep(ctx, 15*time.Second); err != nil {
			return err
		}
	}
	d.c.logf("deleted database " + id)
	return nil
}
