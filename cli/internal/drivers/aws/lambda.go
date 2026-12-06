package aws

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	iamtypes "github.com/aws/aws-sdk-go-v2/service/iam/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const (
	basicExecutionPolicy = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
	// vpcAccessPolicy lets Lambda create the network interfaces of a function that runs in a VPC.
	vpcAccessPolicy = "arn:aws:iam::aws:policy/service-role/AWSLambdaVPCAccessExecutionRole"
	inlinePolicy    = "cloudgear"
	// maxRolePolicyChars is IAM's limit on all the inline policies of one role together.
	maxRolePolicyChars = 10_240
	envOptionPrefix    = "env."
)

var publicStatements = [2]string{"cloudgear-public-url", "cloudgear-public-invoke"}

const lambdaTrustPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`

var (
	notAssumable = regexp.MustCompile(`(?i)cannot be assumed|does not have permissions to call \w+ on EC2`)
	noEC2Access  = regexp.MustCompile(`(?i)does not have permissions to call \w+ on EC2`)
)

// ResolvedNetwork is a VPC with the subnets and security groups a function joins.
type ResolvedNetwork struct {
	VPCID                       string
	SubnetIDs, SecurityGroupIDs []string
}

// networkResolver is set by the network driver; nil blocks vpc functions.
var networkResolver func(ctx context.Context, c *clients, options []config.KV) (*ResolvedNetwork, error)

func (c *clients) resolveNetwork(ctx context.Context, options []config.KV) (*ResolvedNetwork, error) {
	if lookupKV(options, "vpc") == "" {
		return nil, nil
	}
	if networkResolver == nil {
		return nil, errors.New("Functions in a VPC cannot be deployed yet")
	}
	return networkResolver(ctx, c, options)
}

type lambdaDriver struct{ c *clients }

func roleNameFor(functionName string) string { return fitName(functionName+"-role", 64) }

// policyNameFor gives shared imported roles a per-function policy.
func policyNameFor(roleName, functionName string) string {
	if roleName == roleNameFor(functionName) {
		return inlinePolicy
	}
	return fitName(inlinePolicy+"-"+functionName, 128)
}

func urlAuthType(auth string) types.FunctionUrlAuthType {
	if auth == "iam" {
		return types.FunctionUrlAuthTypeAwsIam
	}
	return types.FunctionUrlAuthTypeNone
}

func statementID(kind, principal string) string {
	sum := sha256.Sum256([]byte(principal))
	return "cloudgear-" + kind + "-" + hex.EncodeToString(sum[:])[:12]
}

func accountOf(roleArn string) (string, error) {
	parts := strings.Split(roleArn, ":")
	if len(parts) < 5 || parts[4] == "" {
		return "", errors.New("The function's role has no ARN in state; destroy and apply it again to grant it secrets")
	}
	return parts[4], nil
}

func iamTags(tags Tags) []iamtypes.Tag {
	out := make([]iamtypes.Tag, len(tags))
	for i := range tags {
		out[i] = iamtypes.Tag{Key: &tags[i].Key, Value: &tags[i].Value}
	}
	return out
}

// waitForFunction waits while a function is pending, which it is while Lambda creates the network interfaces of one that joins a VPC.
func (d lambdaDriver) waitForFunction(ctx context.Context, name string, attempts int) error {
	for attempt := 0; attempt < attempts; attempt++ {
		config, err := d.c.lambda().GetFunctionConfiguration(ctx, &lambda.GetFunctionConfigurationInput{FunctionName: &name})
		if err != nil {
			return err
		}
		if config.State == types.StateFailed || config.LastUpdateStatus == types.LastUpdateStatusFailed {
			reason := "undefined"
			if config.StateReason != nil {
				reason = *config.StateReason
			} else if config.LastUpdateStatusReason != nil {
				reason = *config.LastUpdateStatusReason
			}
			return fmt.Errorf("Lambda %s failed: %s", name, reason)
		}
		if config.State == types.StateActive && config.LastUpdateStatus != types.LastUpdateStatusInProgress {
			return nil
		}
		if err := d.c.sleep(ctx, 2*time.Second); err != nil {
			return err
		}
	}
	return fmt.Errorf("Timed out waiting for Lambda %s to become active", name)
}

// putRolePolicy retries because PutRolePolicy can fail with NoSuchEntity for a moment after the role was created.
func (d lambdaDriver) putRolePolicy(ctx context.Context, role, name, document string) error {
	for attempt := 0; ; attempt++ {
		_, err := d.c.iam().PutRolePolicy(ctx, &iam.PutRolePolicyInput{RoleName: &role, PolicyName: &name, PolicyDocument: &document})
		if err == nil {
			return nil
		}
		if attempt >= 5 || !isCode(err, "NoSuchEntity") {
			return err
		}
		if err := d.c.sleep(ctx, 2*time.Second); err != nil {
			return err
		}
	}
}

func (d lambdaDriver) deleteRolePolicy(ctx context.Context, role, name string) error {
	_, err := d.c.iam().DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: &role, PolicyName: &name})
	return ignoreCode(err, "NoSuchEntity")
}

func (d lambdaDriver) detachRolePolicy(ctx context.Context, role, arn string) error {
	_, err := d.c.iam().DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{RoleName: &role, PolicyArn: &arn})
	return ignoreCode(err, "NoSuchEntity")
}

func (d lambdaDriver) attachRolePolicy(ctx context.Context, role, arn string) error {
	_, err := d.c.iam().AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{RoleName: &role, PolicyArn: &arn})
	return err
}

// declaredElsewhere reports a policy name another function on the same role (an imported, shared one) still declares;
// it is not this function's to remove.
func declaredElsewhere(name, roleName, self string, dc apply.DriverContext) bool {
	if dc == nil {
		return false
	}
	for _, other := range dc.Entries() {
		if other.Type != "@aws.Lambda" || other.PhysicalName == self || specString(other.Outputs, "role_name") != roleName {
			continue
		}
		if slices.Contains(policyNames(other.Spec), name) {
			return true
		}
	}
	return false
}

// putPermissions writes the policy cloudgear infers and the ones declared with Policy; previous are names declared
// before, that may be gone now.
func (d lambdaDriver) putPermissions(ctx context.Context, roleName string, spec functionSpec, roleArn string, previous []string, dc apply.DriverContext) error {
	spec, err := resolveDatabases(spec, dc)
	if err != nil {
		return err
	}
	if err := d.allowDatabases(ctx, spec); err != nil {
		return err
	}
	var inferred *string
	if len(spec.Permissions) > 0 || traced(spec) || len(spec.Secrets) > 0 {
		var sc *secretContext
		needsAccount := len(spec.Secrets) > 0
		for _, p := range spec.Permissions {
			needsAccount = needsAccount || p.Type == "@aws.EventBus" || p.Type == "@aws.DynamoDB" || p.Type == "@aws.SES"
		}
		if needsAccount {
			account, err := accountOf(roleArn)
			if err != nil {
				return err
			}
			sc = &secretContext{Account: account, Region: d.c.region}
		}
		doc, err := policyDocument(spec, sc)
		if err != nil {
			return err
		}
		inferred = &doc
	}
	inferredLen := 0
	if inferred != nil {
		inferredLen = utf16Len(*inferred)
	}
	total := inferredLen
	for _, p := range spec.Policies {
		total += utf16Len(p.Document)
	}
	if total > maxRolePolicyChars {
		return fmt.Errorf("The inline policies of %s would total %d characters (cloudgear's own %d, declared %d); IAM allows %d per role", roleName, total, inferredLen, total-inferredLen, maxRolePolicyChars)
	}
	// Removed ones first, so that a replacement of similar size fits.
	for _, name := range previous {
		declared := slices.ContainsFunc(spec.Policies, func(p policySpec) bool { return p.Name == name })
		if !declared && !declaredElsewhere(name, roleName, spec.PhysicalName, dc) {
			if err := d.deleteRolePolicy(ctx, roleName, name); err != nil {
				return err
			}
		}
	}
	own := policyNameFor(roleName, spec.PhysicalName)
	if inferred == nil {
		if err := d.deleteRolePolicy(ctx, roleName, own); err != nil {
			return err
		}
	} else if err := d.putRolePolicy(ctx, roleName, own, *inferred); err != nil {
		return err
	}
	for _, p := range spec.Policies {
		if err := d.putRolePolicy(ctx, roleName, p.Name, p.Document); err != nil {
			return err
		}
	}
	return nil
}

// addPermission skips a statement that is already there; other conflicts, such as an update in progress, are errors.
func (d lambdaDriver) addPermission(ctx context.Context, in *lambda.AddPermissionInput) error {
	_, err := d.c.lambda().AddPermission(ctx, in)
	if isStatementExists(err) {
		return nil
	}
	return err
}

func (d lambdaDriver) removePermission(ctx context.Context, function, id string) error {
	_, err := d.c.lambda().RemovePermission(ctx, &lambda.RemovePermissionInput{FunctionName: &function, StatementId: &id})
	return ignoreCode(err, "ResourceNotFoundException")
}

func (d lambdaDriver) addInvokers(ctx context.Context, function string, principals []string) error {
	for _, principal := range principals {
		if err := d.addPermission(ctx, &lambda.AddPermissionInput{
			FunctionName: &function, StatementId: awssdk.String(statementID("url", principal)), Action: awssdk.String("lambda:InvokeFunctionUrl"),
			Principal: &principal, FunctionUrlAuthType: types.FunctionUrlAuthTypeAwsIam,
		}); err != nil {
			return err
		}
		if err := d.addPermission(ctx, &lambda.AddPermissionInput{
			FunctionName: &function, StatementId: awssdk.String(statementID("invoke", principal)), Action: awssdk.String("lambda:InvokeFunction"),
			Principal: &principal, InvokedViaFunctionUrl: awssdk.Bool(true),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (d lambdaDriver) removeInvokers(ctx context.Context, function string, principals []string) error {
	for _, principal := range principals {
		for _, kind := range []string{"url", "invoke"} {
			if err := d.removePermission(ctx, function, statementID(kind, principal)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d lambdaDriver) addPublic(ctx context.Context, function string) error {
	if err := d.addPermission(ctx, &lambda.AddPermissionInput{
		FunctionName: &function, StatementId: &publicStatements[0], Action: awssdk.String("lambda:InvokeFunctionUrl"),
		Principal: awssdk.String("*"), FunctionUrlAuthType: types.FunctionUrlAuthTypeNone,
	}); err != nil {
		return err
	}
	return d.addPermission(ctx, &lambda.AddPermissionInput{
		FunctionName: &function, StatementId: &publicStatements[1], Action: awssdk.String("lambda:InvokeFunction"),
		Principal: awssdk.String("*"), InvokedViaFunctionUrl: awssdk.Bool(true),
	})
}

func (d lambdaDriver) removePublic(ctx context.Context, function string) error {
	for _, id := range publicStatements {
		if err := d.removePermission(ctx, function, id); err != nil {
			return err
		}
	}
	return nil
}

func (d lambdaDriver) setConcurrency(ctx context.Context, function string, reserved int) error {
	if reserved > 0 {
		_, err := d.c.lambda().PutFunctionConcurrency(ctx, &lambda.PutFunctionConcurrencyInput{FunctionName: &function, ReservedConcurrentExecutions: awssdk.Int32(int32(reserved))})
		return err
	}
	_, err := d.c.lambda().DeleteFunctionConcurrency(ctx, &lambda.DeleteFunctionConcurrencyInput{FunctionName: &function})
	return ignoreCode(err, "ResourceNotFoundException")
}

// environment is the function's variables: a script bundle's source maps, its env, and the env.* options.
func (d lambdaDriver) environment(spec functionSpec, dc apply.DriverContext) (*types.Environment, error) {
	vars := map[string]string{}
	if !spec.Archive {
		vars["NODE_OPTIONS"] = "--enable-source-maps"
	}
	for _, kv := range spec.Env {
		value := kv.Value
		if dc != nil && strings.HasPrefix(value, plan.OutputReference) {
			at := strings.LastIndex(value, "#")
			if at < len(plan.OutputReference) {
				return nil, fmt.Errorf("malformed output reference %q", value)
			}
			key, output := value[len(plan.OutputReference):at], value[at+1:]
			entry, ok := dc.Entry(key)
			found := ""
			if ok {
				found = specString(entry.Outputs, output)
			}
			if found == "" {
				return nil, fmt.Errorf("%s has no %s yet, so %s cannot be set; apply it first", key, output, kv.Key)
			}
			value = found
		}
		vars[kv.Key] = value
	}
	for _, kv := range spec.Options {
		if strings.HasPrefix(kv.Key, envOptionPrefix) {
			vars[kv.Key[len(envOptionPrefix):]] = kv.Value
		}
	}
	return &types.Environment{Variables: vars}, nil
}

func lambdaOptions(spec functionSpec) (*types.TracingConfig, *types.EphemeralStorage) {
	mode := types.TracingModePassThrough
	if m := spec.option("tracing"); m != "" {
		mode = types.TracingMode(m)
	}
	size := int32(512)
	if s := spec.option("ephemeral_storage_mb"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			size = int32(n)
		}
	}
	return &types.TracingConfig{Mode: mode}, &types.EphemeralStorage{Size: &size}
}

func vpcConfig(network *ResolvedNetwork, wasInVpc bool) *types.VpcConfig {
	switch {
	case network != nil:
		return &types.VpcConfig{SubnetIds: network.SubnetIDs, SecurityGroupIds: network.SecurityGroupIDs}
	case wasInVpc:
		return &types.VpcConfig{SubnetIds: []string{}, SecurityGroupIds: []string{}}
	}
	return nil
}

func networkOutputs(network *ResolvedNetwork) apply.Outputs {
	if network == nil {
		return apply.Out("vpc_id", "", "subnet_ids", "", "security_group_ids", "")
	}
	return apply.Out("vpc_id", network.VPCID, "subnet_ids", strings.Join(network.SubnetIDs, ","), "security_group_ids", strings.Join(network.SecurityGroupIDs, ","))
}

func sourceFunction(entry plan.DesiredEntry) *config.Function {
	fn, _ := entry.Source.(*config.Function)
	if fn == nil {
		fn = &config.Function{}
	}
	return fn
}

func handlerOf(spec functionSpec) string {
	if spec.Handler != "" {
		return spec.Handler
	}
	return "index.handler"
}

func (d lambdaDriver) Create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseFunctionSpec(entry.Spec)
	name := entry.PhysicalName
	roleName := roleNameFor(name)
	network, err := d.c.resolveNetwork(ctx, spec.Options)
	if err != nil {
		return nil, err
	}
	// Undo steps for what this call created, on failure.
	var undo []func(context.Context) error
	out, err := d.create(ctx, entry, dc, spec, roleName, network, &undo)
	if err != nil {
		cleanup := context.WithoutCancel(ctx)
		for i := len(undo) - 1; i >= 0; i-- {
			_ = undo[i](cleanup)
		}
		return nil, err
	}
	return out, nil
}

func (d lambdaDriver) create(ctx context.Context, entry plan.DesiredEntry, dc apply.DriverContext, spec functionSpec, roleName string, network *ResolvedNetwork, undo *[]func(context.Context) error) (apply.Outputs, error) {
	name := entry.PhysicalName
	roleInput := &iam.CreateRoleInput{RoleName: &roleName, AssumeRolePolicyDocument: awssdk.String(lambdaTrustPolicy)}
	if d.c.tagger != nil {
		roleInput.Tags = iamTags(d.c.tagger(entry.Name))
	}
	role, err := d.c.iam().CreateRole(ctx, roleInput)
	if err != nil {
		return nil, err
	}
	roleArn := awssdk.ToString(role.Role.Arn)
	*undo = append(*undo, func(ctx context.Context) error {
		_, err := d.c.iam().DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: &roleName})
		return err
	})
	attach := func(arn string) error {
		if err := d.attachRolePolicy(ctx, roleName, arn); err != nil {
			return err
		}
		*undo = append(*undo, func(ctx context.Context) error {
			_, err := d.c.iam().DetachRolePolicy(ctx, &iam.DetachRolePolicyInput{RoleName: &roleName, PolicyArn: &arn})
			return err
		})
		return nil
	}
	if err := attach(basicExecutionPolicy); err != nil {
		return nil, err
	}
	if network != nil {
		if err := attach(vpcAccessPolicy); err != nil {
			return nil, err
		}
	}
	// Registered before the puts: a role that still holds a policy cannot be deleted.
	policyNamesToUndo := append([]string{inlinePolicy}, func() []string {
		var names []string
		for _, p := range spec.Policies {
			names = append(names, p.Name)
		}
		return names
	}()...)
	for _, policy := range policyNamesToUndo {
		*undo = append(*undo, func(ctx context.Context) error {
			_, err := d.c.iam().DeleteRolePolicy(ctx, &iam.DeleteRolePolicyInput{RoleName: &roleName, PolicyName: &policy})
			return err
		})
	}
	if err := d.putPermissions(ctx, roleName, spec, roleArn, nil, dc); err != nil {
		return nil, err
	}

	fn := sourceFunction(entry)
	code, err := d.c.codeFor(fn)
	if err != nil {
		return nil, err
	}
	env, err := d.environment(spec, dc)
	if err != nil {
		return nil, err
	}
	tracing, storage := lambdaOptions(spec)
	input := &lambda.CreateFunctionInput{
		FunctionName: &name, Runtime: types.Runtime(spec.Runtime), Role: &roleArn, Handler: awssdk.String(handlerOf(spec)),
		Code: &types.FunctionCode{ZipFile: code}, MemorySize: awssdk.Int32(int32(spec.MemoryMB)), Timeout: awssdk.Int32(int32(spec.TimeoutS)),
		Environment: env, TracingConfig: tracing, EphemeralStorage: storage, VpcConfig: vpcConfig(network, false),
	}
	if spec.Architecture != "" {
		input.Architectures = []types.Architecture{types.Architecture(spec.Architecture)}
	}
	if d.c.tagger != nil {
		input.Tags = d.c.tagger(entry.Name).Map()
	}
	// A new IAM role takes seconds before Lambda can assume it.
	var created *lambda.CreateFunctionOutput
	for attempt := 0; ; attempt++ {
		created, err = d.c.lambda().CreateFunction(ctx, input)
		if err == nil {
			break
		}
		if attempt >= 10 || !notAssumable.MatchString(errMessage(err)) {
			return nil, err
		}
		if err := d.c.sleep(ctx, 3*time.Second); err != nil {
			return nil, err
		}
	}
	*undo = append(*undo, func(ctx context.Context) error {
		_, err := d.c.lambda().DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: &name})
		return err
	})
	attempts := 60
	if network != nil {
		attempts = 150
	}
	if err := d.waitForFunction(ctx, name, attempts); err != nil {
		return nil, err
	}

	var url string
	if len(fn.Route) > 0 {
		made, err := d.c.lambda().CreateFunctionUrlConfig(ctx, &lambda.CreateFunctionUrlConfigInput{FunctionName: &name, AuthType: urlAuthType(spec.Auth)})
		if err != nil {
			return nil, err
		}
		url = awssdk.ToString(made.FunctionUrl)
		if spec.Auth == "iam" {
			err = d.addInvokers(ctx, name, spec.Invokers)
		} else {
			err = d.addPublic(ctx, name)
		}
		if err != nil {
			return nil, err
		}
	}
	if spec.ReservedConcurrency > 0 {
		if err := d.setConcurrency(ctx, name, spec.ReservedConcurrency); err != nil {
			return nil, err
		}
	}
	out := apply.Out("arn", awssdk.ToString(created.FunctionArn), "role_name", roleName, "role_arn", roleArn)
	if len(fn.Route) > 0 {
		out = out.Set("url", jsonx.String(url))
	}
	if network != nil {
		out = mergeOutputs(out, networkOutputs(network))
	}
	return out, nil
}

func (d lambdaDriver) Update(ctx context.Context, entry plan.DesiredEntry, current state.Entry, changes []string, dc apply.DriverContext) (apply.Outputs, error) {
	spec := parseFunctionSpec(entry.Spec)
	before := parseFunctionSpec(current.Spec)
	name := entry.PhysicalName
	roleName := roleNameFor(name)
	if hasKey(current.Outputs, "role_name") {
		roleName = specString(current.Outputs, "role_name")
	}
	vpcOutputs := apply.Outputs{}
	tracingChanged := traced(spec) != traced(before)
	if slices.Contains(changes, "permissions") || tracingChanged {
		if err := d.putPermissions(ctx, roleName, spec, specString(current.Outputs, "role_arn"), policyNames(current.Spec), dc); err != nil {
			return nil, err
		}
	}
	fn := sourceFunction(entry)
	if slices.Contains(changes, "code") {
		code, err := d.c.codeFor(fn)
		if err != nil {
			return nil, err
		}
		// Dropping the architecture from the config puts the function back on Lambda's default.
		architecture := spec.Architecture
		if architecture == "" && before.Architecture != "" {
			architecture = "x86_64"
		}
		input := &lambda.UpdateFunctionCodeInput{FunctionName: &name, ZipFile: code}
		if architecture != "" {
			input.Architectures = []types.Architecture{types.Architecture(architecture)}
		}
		if _, err := d.c.lambda().UpdateFunctionCode(ctx, input); err != nil {
			return nil, err
		}
		if err := d.waitForFunction(ctx, name, 60); err != nil {
			return nil, err
		}
	}
	// A resource this function reads an output from was replaced; its new value has to be put in the environment.
	refreshed := false
	if slices.Contains(changes, "dependencies") {
		for _, kv := range spec.Env {
			refreshed = refreshed || strings.HasPrefix(kv.Value, plan.OutputReference)
		}
	}
	if slices.Contains(changes, "config") || refreshed {
		out, err := d.updateConfiguration(ctx, name, roleName, spec, current, dc)
		if err != nil {
			return nil, err
		}
		vpcOutputs = out
		previous := before.ReservedConcurrency
		if spec.ReservedConcurrency != previous {
			if err := d.setConcurrency(ctx, name, spec.ReservedConcurrency); err != nil {
				return nil, err
			}
		}
	}
	invokersBefore := before.Invokers
	currentAuth := before.Auth
	if !hasKey(current.Spec, "auth") {
		currentAuth = "iam"
	}
	currentURL := specString(current.Outputs, "url")
	if spec.ScheduledOnly && currentURL != "" {
		if _, err := d.c.lambda().DeleteFunctionUrlConfig(ctx, &lambda.DeleteFunctionUrlConfigInput{FunctionName: &name}); ignoreCode(err, "ResourceNotFoundException") != nil {
			return nil, err
		}
		var err error
		if currentAuth == "iam" {
			err = d.removeInvokers(ctx, name, invokersBefore)
		} else {
			err = d.removePublic(ctx, name)
		}
		if err != nil {
			return nil, err
		}
		return mergeOutputs(vpcOutputs, apply.Out("url", "")), nil
	}
	if currentURL == "" {
		if len(fn.Route) == 0 {
			return vpcOutputs, nil
		}
		made, err := d.c.lambda().CreateFunctionUrlConfig(ctx, &lambda.CreateFunctionUrlConfigInput{FunctionName: &name, AuthType: urlAuthType(spec.Auth)})
		if err != nil {
			return nil, err
		}
		if spec.Auth == "iam" {
			err = d.addInvokers(ctx, name, spec.Invokers)
		} else {
			err = d.addPublic(ctx, name)
		}
		if err != nil {
			return nil, err
		}
		return mergeOutputs(vpcOutputs, apply.Out("url", awssdk.ToString(made.FunctionUrl))), nil
	}
	if slices.Contains(changes, "auth") {
		if _, err := d.c.lambda().UpdateFunctionUrlConfig(ctx, &lambda.UpdateFunctionUrlConfigInput{FunctionName: &name, AuthType: urlAuthType(spec.Auth)}); err != nil {
			return nil, err
		}
		var err error
		if currentAuth == "iam" {
			err = d.removeInvokers(ctx, name, invokersBefore)
		} else {
			err = d.removePublic(ctx, name)
		}
		if err != nil {
			return nil, err
		}
		if spec.Auth == "iam" {
			err = d.addInvokers(ctx, name, spec.Invokers)
		} else {
			err = d.addPublic(ctx, name)
		}
		if err != nil {
			return nil, err
		}
	} else if slices.Contains(changes, "invokers") {
		if err := d.removeInvokers(ctx, name, without(invokersBefore, spec.Invokers)); err != nil {
			return nil, err
		}
		if err := d.addInvokers(ctx, name, without(spec.Invokers, invokersBefore)); err != nil {
			return nil, err
		}
	}
	return vpcOutputs, nil
}

// without lists the items of list that are not in other.
func without(list, other []string) []string {
	var out []string
	for _, item := range list {
		if !slices.Contains(other, item) {
			out = append(out, item)
		}
	}
	return out
}

func (d lambdaDriver) updateConfiguration(ctx context.Context, name, roleName string, spec functionSpec, current state.Entry, dc apply.DriverContext) (apply.Outputs, error) {
	wasInVpc := specOptionsHas(current.Spec, "vpc") || specString(current.Outputs, "vpc_id") != ""
	network, err := d.c.resolveNetwork(ctx, spec.Options)
	if err != nil {
		return nil, err
	}
	ownRole := roleName == roleNameFor(name)
	attachedNow := network != nil && !wasInVpc
	// The role needs network permissions first, imported or not; Lambda accepts it a few seconds later.
	if attachedNow {
		if err := d.attachRolePolicy(ctx, roleName, vpcAccessPolicy); err != nil {
			return nil, err
		}
	}
	err = func() error {
		env, err := d.environment(spec, dc)
		if err != nil {
			return err
		}
		tracing, storage := lambdaOptions(spec)
		input := &lambda.UpdateFunctionConfigurationInput{
			FunctionName: &name, Runtime: types.Runtime(spec.Runtime), Handler: awssdk.String(handlerOf(spec)),
			MemorySize: awssdk.Int32(int32(spec.MemoryMB)), Timeout: awssdk.Int32(int32(spec.TimeoutS)),
			Environment: env, TracingConfig: tracing, EphemeralStorage: storage, VpcConfig: vpcConfig(network, wasInVpc),
		}
		for attempt := 0; ; attempt++ {
			_, err := d.c.lambda().UpdateFunctionConfiguration(ctx, input)
			if err == nil {
				break
			}
			if attempt >= 10 || !noEC2Access.MatchString(errMessage(err)) {
				return err
			}
			if err := d.c.sleep(ctx, 3*time.Second); err != nil {
				return err
			}
		}
		attempts := 60
		if network != nil || wasInVpc {
			attempts = 150
		}
		return d.waitForFunction(ctx, name, attempts)
	}()
	if err != nil {
		// Leave a role cloudgear created as it was; a shared imported role is not touched.
		if attachedNow && ownRole {
			if detachErr := d.detachRolePolicy(ctx, roleName, vpcAccessPolicy); detachErr != nil {
				return nil, detachErr
			}
		}
		return nil, err
	}
	if network == nil && wasInVpc && ownRole {
		if err := d.detachRolePolicy(ctx, roleName, vpcAccessPolicy); err != nil {
			return nil, err
		}
	}
	if network != nil || wasInVpc {
		return networkOutputs(network), nil
	}
	return apply.Outputs{}, nil
}

func specOptionsHas(spec jsonx.Object, key string) bool {
	return stringOption(specOptions(spec), key) != ""
}

func (d lambdaDriver) Delete(ctx context.Context, current state.Entry, dc apply.DriverContext) error {
	name := current.PhysicalName
	roleName := roleNameFor(name)
	if hasKey(current.Outputs, "role_name") {
		roleName = specString(current.Outputs, "role_name")
	}
	if _, err := d.c.lambda().DeleteFunction(ctx, &lambda.DeleteFunctionInput{FunctionName: &name}); ignoreCode(err, "ResourceNotFoundException") != nil {
		return err
	}
	if err := d.deleteRolePolicy(ctx, roleName, policyNameFor(roleName, name)); err != nil {
		return err
	}
	// The policies declared with Policy are cloudgear's to remove, even from a role it leaves in place.
	for _, policy := range policyNames(current.Spec) {
		if declaredElsewhere(policy, roleName, name, dc) {
			continue
		}
		if err := d.deleteRolePolicy(ctx, roleName, policy); err != nil {
			return err
		}
	}
	// Imported roles may be shared; leave them in place.
	if roleName != roleNameFor(name) {
		return nil
	}
	if err := d.detachRolePolicy(ctx, roleName, basicExecutionPolicy); err != nil {
		return err
	}
	if specString(current.Outputs, "vpc_id") != "" || specOptionsHas(current.Spec, "vpc") {
		if err := d.detachRolePolicy(ctx, roleName, vpcAccessPolicy); err != nil {
			return err
		}
	}
	_, err := d.c.iam().DeleteRole(ctx, &iam.DeleteRoleInput{RoleName: &roleName})
	return ignoreCode(err, "NoSuchEntity")
}
