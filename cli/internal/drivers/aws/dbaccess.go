package aws

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

const rdsType = "@aws.RDS"

// outputRef resolves an output reference; other text passes through.
func outputRef(value, what string, dc apply.DriverContext) (string, error) {
	if !strings.HasPrefix(value, plan.OutputReference) {
		return value, nil
	}
	at := strings.LastIndex(value, "#")
	if at < len(plan.OutputReference) {
		return "", fmt.Errorf("malformed output reference %q", value)
	}
	key, output := value[len(plan.OutputReference):at], value[at+1:]
	found := ""
	if dc != nil {
		if entry, ok := dc.Entry(key); ok {
			found = specString(entry.Outputs, output)
		}
	}
	if found == "" {
		return "", fmt.Errorf("%s has no %s yet, so %s cannot be resolved; apply it first", key, output, what)
	}
	return found, nil
}

// resolveDatabases fills database permissions from the database's outputs.
func resolveDatabases(spec functionSpec, dc apply.DriverContext) (functionSpec, error) {
	permissions := append([]permissionSpec{}, spec.Permissions...)
	for i, p := range permissions {
		if p.Type != rdsType {
			continue
		}
		var err error
		if permissions[i].SecretARN, err = outputRef(p.SecretARN, "the master secret of "+p.PhysicalName, dc); err != nil {
			return spec, err
		}
		if permissions[i].Port, err = outputRef(p.Port, "the port of "+p.PhysicalName, dc); err != nil {
			return spec, err
		}
		if permissions[i].SecurityGroups, err = outputRef(p.SecurityGroups, "the security groups of "+p.PhysicalName, dc); err != nil {
			return spec, err
		}
	}
	spec.Permissions = permissions
	return spec, nil
}

// allowDatabases opens each database port to the function's security groups.
func (d lambdaDriver) allowDatabases(ctx context.Context, spec functionSpec) error {
	var databases []permissionSpec
	for _, p := range spec.Permissions {
		if p.Type == rdsType {
			databases = append(databases, p)
		}
	}
	if len(databases) == 0 {
		return nil
	}
	network, err := d.c.resolveNetwork(ctx, spec.Options)
	if err != nil {
		return err
	}
	if network == nil {
		return fmt.Errorf("Function %s has access to a database but runs outside a VPC; give the function a network so it can reach it", spec.PhysicalName)
	}
	for _, p := range databases {
		port, err := strconv.Atoi(p.Port)
		if err != nil || port < 1 {
			return fmt.Errorf("Database %s has no usable port %q", p.PhysicalName, p.Port)
		}
		var pairs []types.UserIdGroupPair
		for _, group := range network.SecurityGroupIDs {
			pairs = append(pairs, types.UserIdGroupPair{GroupId: awssdk.String(group), Description: awssdk.String("cloudgear: " + spec.PhysicalName)})
		}
		for _, target := range strings.Split(p.SecurityGroups, ",") {
			_, err := d.c.ec2().AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
				GroupId: awssdk.String(target),
				IpPermissions: []types.IpPermission{{
					IpProtocol: awssdk.String("tcp"), FromPort: awssdk.Int32(int32(port)), ToPort: awssdk.Int32(int32(port)), UserIdGroupPairs: pairs,
				}},
			})
			if err != nil && !isCode(err, "InvalidPermission.Duplicate") {
				return err
			}
		}
	}
	return nil
}
