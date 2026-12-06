package aws

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
)

func (d lambdaDriver) checkArn(arn string, entry plan.DesiredEntry) error {
	parsed, err := expectArn(arn, "lambda", "a Lambda function")
	if err != nil {
		return err
	}
	parts := strings.Split(parsed.Resource, ":")
	named, qualifier := "", ""
	if len(parts) > 1 {
		named = parts[1]
	}
	if len(parts) > 2 {
		qualifier = parts[2]
	}
	if parts[0] != "function" || named == "" {
		return fmt.Errorf(`"%s" is not a Lambda function ARN`, arn)
	}
	if qualifier != "" {
		return fmt.Errorf(`%s names a version or alias; give the function's own ARN (without ":%s")`, arn, qualifier)
	}
	if named != entry.PhysicalName {
		return fmt.Errorf(`%s is the function "%s", but the config deploys "%s"`, arn, named, entry.PhysicalName)
	}
	if parsed.Region != d.c.region {
		return fmt.Errorf("%s is in %s, but the functions are deployed to %s", arn, parsed.Region, d.c.region)
	}
	return nil
}

func lastSegment(text string) string {
	parts := strings.Split(text, "/")
	return parts[len(parts)-1]
}

// Adopt is read only; the function is recorded and the next apply brings it in line with the config.
func (d lambdaDriver) Adopt(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext, hint apply.AdoptHint) (*apply.Adopted, error) {
	spec := parseFunctionSpec(entry.Spec)
	if hint.ARN != "" {
		if err := d.checkArn(hint.ARN, entry); err != nil {
			return nil, err
		}
	}
	name := entry.PhysicalName
	found, err := d.c.lambda().GetFunction(ctx, &lambda.GetFunctionInput{FunctionName: &name})
	if err != nil {
		if isCode(err, "ResourceNotFoundException") {
			return nil, nil
		}
		return nil, err
	}
	live := found.Configuration
	if live == nil || live.FunctionArn == nil || *live.FunctionArn == "" {
		return nil, nil
	}
	functionArn := *live.FunctionArn
	if hint.ARN != "" {
		have, _ := parseArn(functionArn)
		want, _ := parseArn(hint.ARN)
		if have.Account != want.Account {
			return nil, fmt.Errorf("%s is in another account than the function that was found (%s)", hint.ARN, functionArn)
		}
	}
	if live.PackageType == types.PackageTypeImage {
		return nil, fmt.Errorf(`function "%s" is a container image; cloudgear deploys zip bundles and cannot manage it`, name)
	}
	var urlConfig *lambda.GetFunctionUrlConfigOutput
	if got, err := d.c.lambda().GetFunctionUrlConfig(ctx, &lambda.GetFunctionUrlConfigInput{FunctionName: &name}); err == nil {
		urlConfig = got
	} else if !isCode(err, "ResourceNotFoundException") {
		return nil, err
	}
	var notes []string
	wantEnv, err := d.environment(spec, nil)
	if err != nil {
		return nil, err
	}
	var extra []string
	if live.Environment != nil {
		for key := range live.Environment.Variables {
			if _, ok := wantEnv.Variables[key]; !ok {
				extra = append(extra, key)
			}
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		notes = append(notes, "its environment variables not in the config will be removed: "+strings.Join(extra, ", "))
	}
	handler := handlerOf(spec)
	if live.Handler != nil && *live.Handler != "" && *live.Handler != handler {
		notes = append(notes, fmt.Sprintf(`its handler "%s" will become %s, and its code is replaced by the bundle`, *live.Handler, handler))
	}
	role := ""
	if live.Role != nil {
		role = *live.Role
	}
	roleName := ""
	if role != "" {
		roleName = lastSegment(role)
	}
	if len(spec.Policies) > 0 {
		names := make([]string, len(spec.Policies))
		for i, p := range spec.Policies {
			names[i] = p.Name
		}
		target := "its role"
		if roleName != "" {
			target = roleName
		}
		notes = append(notes, fmt.Sprintf("the policies declared for it (%s) are put on role %s by name, overwriting a policy of that name already there, and are removed again if they leave the code", strings.Join(names, ", "), target))
	}
	var vpc *types.VpcConfigResponse
	if live.VpcConfig != nil && live.VpcConfig.VpcId != nil && *live.VpcConfig.VpcId != "" {
		vpc = live.VpcConfig
	}
	if vpc != nil && spec.option("vpc") == "" {
		notes = append(notes, fmt.Sprintf("it runs in VPC %s, and will be taken out of it because the config has no network", *vpc.VpcId))
	}
	concurrency := 0
	if found.Concurrency != nil && found.Concurrency.ReservedConcurrentExecutions != nil {
		concurrency = int(*found.Concurrency.ReservedConcurrentExecutions)
	}
	var files []apply.AdoptFile
	if hint.ExportPolicies {
		if roleName == "" {
			notes = append(notes, "it has no role, so there are no policies to export")
		} else if exported, err := d.exportRolePolicies(ctx, roleName, []string{policyNameFor(roleName, name)}, &notes); err != nil {
			notes = append(notes, fmt.Sprintf("the policies of role %s could not be exported (%s); the function is imported anyway", roleName, errMessage(err)))
		} else {
			files = exported
		}
	}
	outputs := apply.Out("arn", functionArn)
	if role != "" {
		outputs = outputs.Set("role_arn", jsonx.String(role)).Set("role_name", jsonx.String(roleName))
	}
	if urlConfig != nil && urlConfig.FunctionUrl != nil && *urlConfig.FunctionUrl != "" {
		outputs = outputs.Set("url", jsonx.String(*urlConfig.FunctionUrl))
	}
	if vpc != nil {
		outputs = outputs.Set("vpc_id", jsonx.String(*vpc.VpcId)).Set("subnet_ids", jsonx.String(strings.Join(vpc.SubnetIds, ","))).Set("security_group_ids", jsonx.String(strings.Join(vpc.SecurityGroupIds, ",")))
	}
	recorded := jsonx.Object{}.Set("reserved_concurrency", jsonx.Number(strconv.Itoa(concurrency)))
	if urlConfig != nil && urlConfig.AuthType != "" {
		auth := "iam"
		if urlConfig.AuthType == types.FunctionUrlAuthTypeNone {
			auth = "none"
		}
		recorded = recorded.Set("auth", jsonx.String(auth))
	}
	return &apply.Adopted{Files: files, Outputs: outputs, Spec: recorded, Notes: notes}, nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_+=,.@-]`)
var onlyDots = regexp.MustCompile(`^\.+$`)

// safeName replaces each UTF-16 unit outside the allowed set, as the TypeScript does.
func safeName(name string) string {
	var out strings.Builder
	for _, r := range name {
		if r < 0x10000 {
			out.WriteString(unsafeName.ReplaceAllString(string(r), "_"))
		} else {
			out.WriteString("__")
		}
	}
	return out.String()
}

// decodePolicyDocument reads a URL-encoded policy document, or a plain one.
func decodePolicyDocument(document string) (jsonx.Value, error) {
	if unescaped, err := url.PathUnescape(document); err == nil {
		if parsed, err := jsonx.Parse(unescaped); err == nil {
			return parsed, nil
		}
	}
	return jsonx.Parse(document)
}

func jsonFile(value jsonx.Value) string { return jsonx.Marshal(value) + "\n" }

// exportRolePolicies reads every policy of a role except the skipped ones, as files.
func (d lambdaDriver) exportRolePolicies(ctx context.Context, roleName string, skip []string, notes *[]string) ([]apply.AdoptFile, error) {
	client := d.c.iam()
	var files []apply.AdoptFile
	folder := safeName(roleName)
	if onlyDots.MatchString(roleName) {
		folder = fmt.Sprintf("role-%d-dots", len(utf16.Encode([]rune(roleName))))
	}
	used := map[string]bool{}
	place := func(stem string) string {
		path := folder + "/" + stem + ".json"
		for n := 2; used[path]; n++ {
			path = fmt.Sprintf("%s/%s-%d.json", folder, stem, n)
		}
		used[path] = true
		return path
	}
	var missing, inline, awsManaged []string
	type managed struct{ name, arn string }
	var customerManaged []managed
	var marker *string
	for {
		page, err := client.ListRolePolicies(ctx, &iam.ListRolePoliciesInput{RoleName: &roleName, Marker: marker})
		if err != nil {
			return nil, err
		}
		for _, policyName := range page.PolicyNames {
			if slices.Contains(skip, policyName) {
				continue
			}
			got, err := client.GetRolePolicy(ctx, &iam.GetRolePolicyInput{RoleName: &roleName, PolicyName: &policyName})
			if err != nil {
				if !isCode(err, "NoSuchEntity") {
					return nil, err
				}
				missing = append(missing, policyName)
				continue
			}
			document, err := decodePolicyDocument(derefString(got.PolicyDocument))
			if err != nil {
				return nil, err
			}
			files = append(files, apply.AdoptFile{Path: place("inline-" + safeName(policyName)), Content: jsonFile(document)})
			inline = append(inline, policyName)
		}
		if !page.IsTruncated {
			break
		}
		marker = page.Marker
	}
	marker = nil
	for {
		page, err := client.ListAttachedRolePolicies(ctx, &iam.ListAttachedRolePoliciesInput{RoleName: &roleName, Marker: marker})
		if err != nil {
			return nil, err
		}
		for _, attached := range page.AttachedPolicies {
			arn, policyName := derefString(attached.PolicyArn), derefString(attached.PolicyName)
			if strings.Contains(arn, ":iam::aws:policy/") {
				awsManaged = append(awsManaged, arn)
				continue
			}
			policy, err := client.GetPolicy(ctx, &iam.GetPolicyInput{PolicyArn: &arn})
			var version *iam.GetPolicyVersionOutput
			if err == nil {
				version, err = client.GetPolicyVersion(ctx, &iam.GetPolicyVersionInput{PolicyArn: &arn, VersionId: policy.Policy.DefaultVersionId})
			}
			if err != nil {
				if !isCode(err, "NoSuchEntity") {
					return nil, err
				}
				missing = append(missing, policyName)
				continue
			}
			document, err := decodePolicyDocument(derefString(version.PolicyVersion.Document))
			if err != nil {
				return nil, err
			}
			files = append(files, apply.AdoptFile{Path: place("managed-" + safeName(policyName)), Content: jsonFile(document)})
			customerManaged = append(customerManaged, managed{policyName, arn})
		}
		if !page.IsTruncated {
			break
		}
		marker = page.Marker
	}
	strings_ := func(items []string) jsonx.Array {
		out := jsonx.Array{}
		for _, item := range items {
			out = append(out, jsonx.String(item))
		}
		return out
	}
	customer := jsonx.Array{}
	for _, m := range customerManaged {
		customer = append(customer, jsonx.Object{}.Set("name", jsonx.String(m.name)).Set("arn", jsonx.String(m.arn)))
	}
	index := jsonx.Object{}.Set("role", jsonx.String(roleName)).Set("inline", strings_(inline)).Set("customerManaged", customer).Set("awsManaged", strings_(awsManaged))
	if len(missing) > 0 {
		index = index.Set("removedWhileReading", strings_(missing))
	}
	files = append(files, apply.AdoptFile{Path: folder + "/index.json", Content: jsonFile(index)})
	*notes = append(*notes, fmt.Sprintf("the policies of role %s were exported (%d inline, %d customer-managed, %d AWS-managed); cloudgear does not manage them. The role's permissions boundary and trust policy are not exported", roleName, len(inline), len(customerManaged), len(awsManaged)))
	return files, nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
