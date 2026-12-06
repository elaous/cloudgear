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
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	"github.com/aws/aws-sdk-go-v2/service/elasticache/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	cacheAttempts = 80
	cacheWait     = 15 * time.Second
)

var (
	cacheNodeTypes   = map[string]string{"micro": "cache.t4g.micro", "small": "cache.t4g.small", "medium": "cache.t4g.medium"}
	cacheFailedState = map[string]bool{"create-failed": true, "incompatible-network": true, "snapshot-failed": true, "restore-failed": true}
)

type ElastiCacheAPI interface {
	DescribeReplicationGroups(ctx context.Context, in *elasticache.DescribeReplicationGroupsInput, opts ...func(*elasticache.Options)) (*elasticache.DescribeReplicationGroupsOutput, error)
	DescribeCacheClusters(ctx context.Context, in *elasticache.DescribeCacheClustersInput, opts ...func(*elasticache.Options)) (*elasticache.DescribeCacheClustersOutput, error)
	CreateCacheSubnetGroup(ctx context.Context, in *elasticache.CreateCacheSubnetGroupInput, opts ...func(*elasticache.Options)) (*elasticache.CreateCacheSubnetGroupOutput, error)
	CreateCacheCluster(ctx context.Context, in *elasticache.CreateCacheClusterInput, opts ...func(*elasticache.Options)) (*elasticache.CreateCacheClusterOutput, error)
	CreateReplicationGroup(ctx context.Context, in *elasticache.CreateReplicationGroupInput, opts ...func(*elasticache.Options)) (*elasticache.CreateReplicationGroupOutput, error)
	DeleteCacheCluster(ctx context.Context, in *elasticache.DeleteCacheClusterInput, opts ...func(*elasticache.Options)) (*elasticache.DeleteCacheClusterOutput, error)
	DeleteReplicationGroup(ctx context.Context, in *elasticache.DeleteReplicationGroupInput, opts ...func(*elasticache.Options)) (*elasticache.DeleteReplicationGroupOutput, error)
	DeleteCacheSubnetGroup(ctx context.Context, in *elasticache.DeleteCacheSubnetGroupInput, opts ...func(*elasticache.Options)) (*elasticache.DeleteCacheSubnetGroupOutput, error)
}

func (c *clients) elasticache() ElastiCacheAPI {
	return clientOf(c, "elasticache", "", func(cfg awssdk.Config) ElastiCacheAPI { return elasticache.NewFromConfig(cfg) })
}

// foundCache is a cache as AWS shows it: a replication group serves valkey and redis, a cluster serves memcached.
type foundCache struct {
	cluster          bool
	status, nodeType string
	host, port       string
}

func cacheWanted(options map[string]string) (engine, nodeType string) {
	engine = options["engine"]
	if engine == "" {
		engine = "valkey"
	}
	size, ok := options["size"]
	if !ok {
		size = "micro"
	}
	return engine, cacheNodeTypes[size]
}

func cacheOutputs(id string, found *foundCache, network *ResolvedNetwork) apply.Outputs {
	endpoint := ""
	if found.host != "" && found.port != "" {
		endpoint = found.host + ":" + found.port
	}
	out := apply.Out("id", id, "endpoint", endpoint, "host", found.host, "port", found.port)
	if network != nil {
		out = out.Set("vpc_id", jsonx.String(network.VPCID)).Set("subnet_ids", jsonx.String(strings.Join(network.SubnetIDs, ","))).Set("security_group_ids", jsonx.String(strings.Join(network.SecurityGroupIDs, ",")))
	}
	return out
}

func cacheDifferences(found *foundCache, engine, nodeType string) []string {
	var out []string
	if (engine == "memcached") != found.cluster {
		kind := "valkey or redis"
		if found.cluster {
			kind = "memcached"
		}
		out = append(out, fmt.Sprintf("it is a %s cache (config: %s)", kind, engine))
	}
	if found.nodeType != "" && found.nodeType != nodeType {
		out = append(out, fmt.Sprintf("node type is %s (config: %s)", found.nodeType, nodeType))
	}
	return out
}

func endpointOf(address *string, port *int32) (string, string) {
	port_ := ""
	if port != nil {
		port_ = strconv.Itoa(int(*port))
	}
	return awssdk.ToString(address), port_
}

type elastiCacheDriver struct{ c *clients }

func (d elastiCacheDriver) Protect(current state.Entry) string {
	if destroyAllowed(current) {
		return ""
	}
	return fmt.Sprintf(`Refusing to delete cache "%s": it holds data. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d elastiCacheDriver) find(ctx context.Context, id string) (*foundCache, error) {
	api := d.c.elasticache()
	groups, err := api.DescribeReplicationGroups(ctx, &elasticache.DescribeReplicationGroupsInput{ReplicationGroupId: &id})
	if err != nil {
		if !isCode(err, "ReplicationGroupNotFoundFault") {
			return nil, err
		}
	} else if len(groups.ReplicationGroups) > 0 {
		group := groups.ReplicationGroups[0]
		var endpoint *types.Endpoint
		if len(group.NodeGroups) > 0 && group.NodeGroups[0].PrimaryEndpoint != nil {
			endpoint = group.NodeGroups[0].PrimaryEndpoint
		} else {
			endpoint = group.ConfigurationEndpoint
		}
		found := &foundCache{status: awssdk.ToString(group.Status), nodeType: awssdk.ToString(group.CacheNodeType)}
		if endpoint != nil {
			found.host, found.port = endpointOf(endpoint.Address, endpoint.Port)
		}
		return found, nil
	}
	clusters, err := api.DescribeCacheClusters(ctx, &elasticache.DescribeCacheClustersInput{CacheClusterId: &id, ShowCacheNodeInfo: awssdk.Bool(true)})
	if err != nil {
		if !isCode(err, "CacheClusterNotFoundFault") {
			return nil, err
		}
		return nil, nil
	}
	if len(clusters.CacheClusters) == 0 {
		return nil, nil
	}
	cluster := clusters.CacheClusters[0]
	endpoint := cluster.ConfigurationEndpoint
	if endpoint == nil && len(cluster.CacheNodes) > 0 {
		endpoint = cluster.CacheNodes[0].Endpoint
	}
	found := &foundCache{cluster: true, status: awssdk.ToString(cluster.CacheClusterStatus), nodeType: awssdk.ToString(cluster.CacheNodeType)}
	if endpoint != nil {
		found.host, found.port = endpointOf(endpoint.Address, endpoint.Port)
	}
	return found, nil
}

// available waits for the cache; creating takes minutes, and the next apply adopts it if this one gives up.
func (d elastiCacheDriver) available(ctx context.Context, id string) (*foundCache, error) {
	for attempt := 0; attempt < cacheAttempts; attempt++ {
		found, err := d.find(ctx, id)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, fmt.Errorf(`Cache "%s" disappeared while waiting for it`, id)
		}
		if cacheFailedState[found.status] {
			return nil, fmt.Errorf(`Cache "%s" ended up %s; delete it in the console and apply again`, id, found.status)
		}
		if found.status == "available" && found.host != "" {
			return found, nil
		}
		if err := d.c.sleep(ctx, cacheWait); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf(`Cache "%s" is still not available after %d minutes; run apply again`, id, int(cacheAttempts*cacheWait/time.Minute))
}

func (d elastiCacheDriver) gone(ctx context.Context, id string) error {
	for attempt := 0; attempt < cacheAttempts; attempt++ {
		found, err := d.find(ctx, id)
		if err != nil {
			return err
		}
		if found == nil {
			return nil
		}
		if err := d.c.sleep(ctx, cacheWait); err != nil {
			return err
		}
	}
	return fmt.Errorf(`Cache "%s" is still being deleted after %d minutes; run apply again`, id, int(cacheAttempts*cacheWait/time.Minute))
}

func elastiCacheTags(c *clients, name string) []types.Tag {
	if c.tagger == nil {
		return nil
	}
	var tags []types.Tag
	for _, tag := range c.tagger(name) {
		tags = append(tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
	}
	return tags
}

func (d elastiCacheDriver) ensure(ctx context.Context, entry plan.DesiredEntry) (apply.Outputs, error) {
	id := entry.PhysicalName
	options := optionMap(entry.Spec)
	engine, nodeType := cacheWanted(options)
	api := d.c.elasticache()
	// Resolved first so a wrong network fails before anything is created.
	network, err := d.c.networkOf(ctx, networkOptions(options))
	if err != nil {
		return nil, err
	}
	if network == nil {
		return nil, fmt.Errorf(`Cache "%s" has no network; this is a bug in the generated config`, entry.Name)
	}
	found, err := d.find(ctx, id)
	if err != nil {
		return nil, err
	}
	if found != nil {
		if problems := cacheDifferences(found, engine, nodeType); len(problems) > 0 {
			return nil, fmt.Errorf(`Cache "%s" already exists but %s; AWS cannot change that in place, so migrate the data by hand and use a new name`, id, strings.Join(problems, " and "))
		}
		d.c.logf("adopted existing cache " + id)
	} else {
		description := "cloudgear: " + entry.Name
		if _, err := api.CreateCacheSubnetGroup(ctx, &elasticache.CreateCacheSubnetGroupInput{
			CacheSubnetGroupName: &id, CacheSubnetGroupDescription: &description, SubnetIds: network.SubnetIDs, Tags: elastiCacheTags(d.c, entry.Name),
		}); err != nil && !isCode(err, "CacheSubnetGroupAlreadyExistsFault") {
			return nil, err
		}
		tags := elastiCacheTags(d.c, entry.Name)
		if engine == "memcached" {
			_, err = api.CreateCacheCluster(ctx, &elasticache.CreateCacheClusterInput{
				CacheClusterId: &id, Engine: awssdk.String("memcached"), NumCacheNodes: awssdk.Int32(1),
				CacheNodeType: &nodeType, CacheSubnetGroupName: &id, SecurityGroupIds: network.SecurityGroupIDs, Tags: tags,
			})
		} else {
			_, err = api.CreateReplicationGroup(ctx, &elasticache.CreateReplicationGroupInput{
				ReplicationGroupId: &id, ReplicationGroupDescription: &description, Engine: &engine, NumCacheClusters: awssdk.Int32(1),
				AutomaticFailoverEnabled: awssdk.Bool(false), AtRestEncryptionEnabled: awssdk.Bool(true), TransitEncryptionEnabled: awssdk.Bool(false),
				CacheNodeType: &nodeType, CacheSubnetGroupName: &id, SecurityGroupIds: network.SecurityGroupIDs, Tags: tags,
			})
		}
		if err == nil {
			d.c.logf(fmt.Sprintf("creating cache %s; this takes several minutes", id))
		} else if !isCode(err, "ReplicationGroupAlreadyExistsFault", "CacheClusterAlreadyExistsFault") {
			return nil, err
		}
	}
	found, err = d.available(ctx, id)
	if err != nil {
		return nil, err
	}
	return cacheOutputs(id, found, network), nil
}

func (d elastiCacheDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d elastiCacheDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	before, after := networkOptions(optionMap(current.Spec)), networkOptions(optionMap(entry.Spec))
	// An imported entry records no network until its first apply.
	if _, recorded := before["vpc"]; recorded && !reflect.DeepEqual(before, after) {
		return nil, fmt.Errorf(`Cache "%s": its network cannot change in place; migrate the data by hand and use a new name`, entry.PhysicalName)
	}
	return d.ensure(ctx, entry)
}

func (d elastiCacheDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return errors.New(reason)
	}
	id := current.PhysicalName
	api := d.c.elasticache()
	found, err := d.find(ctx, id)
	if err != nil {
		return err
	}
	if found != nil {
		// A cache that is still being created or changed refuses a delete until it settles.
		if found.status != "deleting" && !cacheFailedState[found.status] && found.status != "available" {
			_, _ = d.available(ctx, id)
		}
		if found.status != "deleting" {
			if found.cluster {
				_, err = api.DeleteCacheCluster(ctx, &elasticache.DeleteCacheClusterInput{CacheClusterId: &id})
			} else {
				_, err = api.DeleteReplicationGroup(ctx, &elasticache.DeleteReplicationGroupInput{ReplicationGroupId: &id})
			}
			if err != nil && !isCode(err, "ReplicationGroupNotFoundFault", "CacheClusterNotFoundFault") {
				return err
			}
			d.c.logf(fmt.Sprintf("deleting cache %s; this takes several minutes", id))
		}
		if err := d.gone(ctx, id); err != nil {
			return err
		}
	}
	// The group can still read as in use for a moment after the cache is gone.
	for attempt := 0; ; attempt++ {
		_, err := api.DeleteCacheSubnetGroup(ctx, &elasticache.DeleteCacheSubnetGroupInput{CacheSubnetGroupName: &id})
		if err == nil || isCode(err, "CacheSubnetGroupNotFoundFault") {
			break
		}
		if !isCode(err, "CacheSubnetGroupInUse") || attempt >= 8 {
			return err
		}
		if err := d.c.sleep(ctx, 15*time.Second); err != nil {
			return err
		}
	}
	d.c.logf("deleted cache " + id)
	return nil
}
