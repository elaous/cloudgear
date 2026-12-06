package aws

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
	if network != nil {
		out = out.Set("vpc_id", jsonx.String(network.VPCID)).Set("subnet_ids", jsonx.String(strings.Join(network.SubnetIDs, ","))).Set("security_group_ids", jsonx.String(strings.Join(network.SecurityGroupIDs, ",")))
	}
	return out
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

// The next apply adopts the database if this one gives up.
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
func rdsDifferences(db *types.DBInstance, w rdsWanted) []string {
	var out []string
	if engine := awssdk.ToString(db.Engine); engine != "postgres" {
		out = append(out, fmt.Sprintf("it runs %s (config: postgres)", engine))
	}
	if have := majorOf(awssdk.ToString(db.EngineVersion)); w.versionSet && have != majorOf(w.version) {
		out = append(out, fmt.Sprintf("it runs Postgres %s (config: %s)", have, majorOf(w.version)))
	}
	return out
}

func (d rdsDriver) ensure(ctx context.Context, entry plan.DesiredEntry) (apply.Outputs, error) {
	id := entry.PhysicalName
	options := optionMap(entry.Spec)
	want := rdsWantedOf(options)
	api := d.c.rds()
	// Resolved first so a wrong network fails before anything is created.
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
	if found != nil {
		if problems := rdsDifferences(found, want); len(problems) > 0 {
			return nil, fmt.Errorf(`Database "%s" already exists but %s; cloudgear does not upgrade or replace engines in place, so migrate the data by hand and use a new name`, id, strings.Join(problems, " and "))
		}
		d.c.logf("adopted existing database " + id)
	} else if err := d.create(ctx, entry, want, network); err != nil {
		return nil, err
	}
	db, err := d.available(ctx, id)
	if err != nil {
		return nil, err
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
			return nil, &apply.PartialError{Cause: err, Outputs: rdsOutputs(id, db, network)}
		}
		d.c.logf("updating database " + id)
		updated, err := d.available(ctx, id)
		if err != nil {
			return nil, &apply.PartialError{Cause: err, Outputs: rdsOutputs(id, db, network)}
		}
		db = updated
	}
	return rdsOutputs(id, db, network), nil
}

func (d rdsDriver) create(ctx context.Context, entry plan.DesiredEntry, want rdsWanted, network *ResolvedNetwork) error {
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
	if isCode(err, "DBInstanceAlreadyExists") {
		return nil
	}
	if createdGroup {
		// The group is ours alone and nothing uses it yet; a cancel must not leave it behind.
		_, _ = api.DeleteDBSubnetGroup(context.WithoutCancel(ctx), &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: &id})
	}
	return err
}

func (d rdsDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d rdsDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	before, after := networkOptions(optionMap(current.Spec)), networkOptions(optionMap(entry.Spec))
	// An imported entry records no network until its first apply.
	if _, recorded := before["vpc"]; recorded && !reflect.DeepEqual(before, after) {
		return nil, fmt.Errorf(`Database "%s": its network cannot change in place; migrate the data by hand and use a new name`, entry.PhysicalName)
	}
	return d.ensure(ctx, entry)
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
			_, _ = d.available(ctx, id)
		}
		if status != "deleting" {
			// A cancel between the two calls would leave an unprotected database.
			call := context.WithoutCancel(ctx)
			if awssdk.ToBool(db.DeletionProtection) {
				if _, err := api.ModifyDBInstance(call, &rds.ModifyDBInstanceInput{DBInstanceIdentifier: &id, DeletionProtection: awssdk.Bool(false), ApplyImmediately: awssdk.Bool(true)}); err != nil && !isCode(err, "DBInstanceNotFound") {
					return err
				}
			}
			snapshot := id + "-final-" + time.Now().UTC().Format("20060102-150405")
			if _, err := api.DeleteDBInstance(call, &rds.DeleteDBInstanceInput{DBInstanceIdentifier: &id, SkipFinalSnapshot: awssdk.Bool(false), FinalDBSnapshotIdentifier: &snapshot, DeleteAutomatedBackups: awssdk.Bool(false)}); err != nil && !isCode(err, "DBInstanceNotFound") {
				return err
			}
			d.c.logf(fmt.Sprintf("deleting database %s; the final snapshot is %s", id, snapshot))
		}
		if err := d.gone(ctx, id); err != nil {
			return err
		}
	}
	// The group can read as in use briefly.
	for attempt := 0; ; attempt++ {
		_, err := api.DeleteDBSubnetGroup(ctx, &rds.DeleteDBSubnetGroupInput{DBSubnetGroupName: &id})
		if err == nil || isCode(err, "DBSubnetGroupNotFoundFault") {
			break
		}
		if !isCode(err, "InvalidDBSubnetGroupStateFault") || attempt >= 8 {
			return err
		}
		if err := d.c.sleep(ctx, 15*time.Second); err != nil {
			return err
		}
	}
	d.c.logf("deleted database " + id)
	return nil
}
