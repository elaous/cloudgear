package aws

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	awssdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/state"
)

const defaultKeepUntaggedDays = 14

type ECRAPI interface {
	CreateRepository(ctx context.Context, in *ecr.CreateRepositoryInput, opts ...func(*ecr.Options)) (*ecr.CreateRepositoryOutput, error)
	DeleteRepository(ctx context.Context, in *ecr.DeleteRepositoryInput, opts ...func(*ecr.Options)) (*ecr.DeleteRepositoryOutput, error)
	DescribeRepositories(ctx context.Context, in *ecr.DescribeRepositoriesInput, opts ...func(*ecr.Options)) (*ecr.DescribeRepositoriesOutput, error)
	GetLifecyclePolicy(ctx context.Context, in *ecr.GetLifecyclePolicyInput, opts ...func(*ecr.Options)) (*ecr.GetLifecyclePolicyOutput, error)
	PutLifecyclePolicy(ctx context.Context, in *ecr.PutLifecyclePolicyInput, opts ...func(*ecr.Options)) (*ecr.PutLifecyclePolicyOutput, error)
	DeleteLifecyclePolicy(ctx context.Context, in *ecr.DeleteLifecyclePolicyInput, opts ...func(*ecr.Options)) (*ecr.DeleteLifecyclePolicyOutput, error)
	PutImageScanningConfiguration(ctx context.Context, in *ecr.PutImageScanningConfigurationInput, opts ...func(*ecr.Options)) (*ecr.PutImageScanningConfigurationOutput, error)
	PutImageTagMutability(ctx context.Context, in *ecr.PutImageTagMutabilityInput, opts ...func(*ecr.Options)) (*ecr.PutImageTagMutabilityOutput, error)
}

func (c *clients) ecr() ECRAPI {
	return clientOf(c, "ecr", "", func(cfg awssdk.Config) ECRAPI { return ecr.NewFromConfig(cfg) })
}

// ecrWanted is what the config sets; untagged images expire after keepUntaggedDays when expire is set.
type ecrWanted struct {
	scanOnPush, immutable, expire bool
	keepUntaggedDays              int
}

func ecrWantedOf(spec jsonx.Object) ecrWanted {
	options := optionMap(spec)
	w := ecrWanted{scanOnPush: options["scan_on_push"] != "false", immutable: options["immutable_tags"] == "true"}
	if options["keep_untagged_days"] != "off" {
		w.expire = true
		w.keepUntaggedDays = defaultKeepUntaggedDays
		if days, err := strconv.Atoi(options["keep_untagged_days"]); err == nil {
			w.keepUntaggedDays = days
		}
	}
	return w
}

type lifecycleRule struct {
	RulePriority int    `json:"rulePriority"`
	Description  string `json:"description"`
	Selection    struct {
		TagStatus   string `json:"tagStatus"`
		CountType   string `json:"countType"`
		CountUnit   string `json:"countUnit"`
		CountNumber int    `json:"countNumber"`
	} `json:"selection"`
	Action struct {
		Type string `json:"type"`
	} `json:"action"`
}

func lifecyclePolicy(days int) string {
	rule := lifecycleRule{RulePriority: 1, Description: fmt.Sprintf("cloudgear: expire untagged images after %d days", days)}
	rule.Selection.TagStatus, rule.Selection.CountType, rule.Selection.CountUnit, rule.Selection.CountNumber = "untagged", "sinceImagePushed", "days", days
	rule.Action.Type = "expire"
	data, _ := json.Marshal(map[string][]lifecycleRule{"rules": {rule}})
	return string(data)
}

// canonicalPolicy is a policy with its keys sorted, so equal policies compare equal; unparsable text stays as it is.
func canonicalPolicy(text string) string {
	parsed, err := jsonx.Parse(text)
	if err != nil {
		return text
	}
	return jsonx.MarshalCompact(jsonx.SortKeys(parsed))
}

// writtenByCloudgear is true when every rule of a policy says so in its description.
func writtenByCloudgear(text string) bool {
	parsed, err := jsonx.Parse(text)
	if err != nil {
		return false
	}
	policy, _ := parsed.(jsonx.Object)
	rules, _ := policy.MustGet("rules").(jsonx.Array)
	if len(rules) == 0 {
		return false
	}
	for _, rule := range rules {
		o, ok := rule.(jsonx.Object)
		if !ok || !strings.HasPrefix(specString(o, "description"), "cloudgear:") {
			return false
		}
	}
	return true
}

// tagsDiffer leaves the _WITH_EXCLUSION modes be: they carry filters cloudgear cannot express.
func tagsDiffer(repo types.Repository, want ecrWanted) bool {
	if strings.HasSuffix(string(repo.ImageTagMutability), "_WITH_EXCLUSION") {
		return false
	}
	return (repo.ImageTagMutability == types.ImageTagMutabilityImmutable) != want.immutable
}

func ecrOutputs(repo types.Repository, lifecycle string) apply.Outputs {
	return apply.Out("arn", awssdk.ToString(repo.RepositoryArn), "uri", awssdk.ToString(repo.RepositoryUri), "lifecycle", lifecycle)
}

type ecrDriver struct{ c *clients }

func (d ecrDriver) Protect(current state.Entry) string {
	if destroyAllowed(current) {
		return ""
	}
	return fmt.Sprintf(`Refusing to delete ECR repository "%s": it may hold images. Declare it with allowDestroy: true, apply, then remove it.`, current.PhysicalName)
}

func (d ecrDriver) describe(ctx context.Context, name string) (*types.Repository, error) {
	out, err := d.c.ecr().DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RepositoryNames: []string{name}})
	if err != nil {
		if isCode(err, "RepositoryNotFoundException") {
			return nil, nil
		}
		return nil, err
	}
	if len(out.Repositories) == 0 {
		return nil, nil
	}
	return &out.Repositories[0], nil
}

func (d ecrDriver) lifecycleOf(ctx context.Context, name string) (string, bool, error) {
	out, err := d.c.ecr().GetLifecyclePolicy(ctx, &ecr.GetLifecyclePolicyInput{RepositoryName: &name})
	if err != nil {
		if isCode(err, "LifecyclePolicyNotFoundException") {
			return "", false, nil
		}
		return "", false, err
	}
	if out.LifecyclePolicyText == nil {
		return "", false, nil
	}
	return *out.LifecyclePolicyText, true, nil
}

// converge decides any lifecycle conflict before changing a setting, so a refusal leaves the repository as it was.
func (d ecrDriver) converge(ctx context.Context, name string, repo types.Repository, want ecrWanted) (string, error) {
	api := d.c.ecr()
	existing, hasExisting, err := d.lifecycleOf(ctx, name)
	if err != nil {
		return "", err
	}
	policy := ""
	if want.expire {
		policy = lifecyclePolicy(want.keepUntaggedDays)
	}
	if policy != "" && hasExisting && canonicalPolicy(existing) != canonicalPolicy(policy) && !writtenByCloudgear(existing) {
		return "", fmt.Errorf(`ECR repository "%s" already has a lifecycle policy that cloudgear did not write; set keepUntaggedDays: false to leave it alone, or delete that policy`, name)
	}
	scanning := repo.ImageScanningConfiguration != nil && repo.ImageScanningConfiguration.ScanOnPush
	if scanning != want.scanOnPush {
		if _, err := api.PutImageScanningConfiguration(ctx, &ecr.PutImageScanningConfigurationInput{RepositoryName: &name, ImageScanningConfiguration: &types.ImageScanningConfiguration{ScanOnPush: want.scanOnPush}}); err != nil {
			return "", err
		}
	}
	if tagsDiffer(repo, want) {
		mutability := types.ImageTagMutabilityMutable
		if want.immutable {
			mutability = types.ImageTagMutabilityImmutable
		}
		if _, err := api.PutImageTagMutability(ctx, &ecr.PutImageTagMutabilityInput{RepositoryName: &name, ImageTagMutability: mutability}); err != nil {
			return "", err
		}
	}
	if policy == "" {
		if hasExisting && writtenByCloudgear(existing) {
			if _, err := api.DeleteLifecyclePolicy(ctx, &ecr.DeleteLifecyclePolicyInput{RepositoryName: &name}); err != nil {
				return "", err
			}
		}
		return "unmanaged", nil
	}
	if !hasExisting || canonicalPolicy(existing) != canonicalPolicy(policy) {
		if _, err := api.PutLifecyclePolicy(ctx, &ecr.PutLifecyclePolicyInput{RepositoryName: &name, LifecyclePolicyText: &policy}); err != nil {
			return "", err
		}
	}
	return "managed", nil
}

func (d ecrDriver) ensure(ctx context.Context, entry plan.DesiredEntry) (apply.Outputs, error) {
	want := ecrWantedOf(entry.Spec)
	name := entry.PhysicalName
	repo, err := d.describe(ctx, name)
	if err != nil {
		return nil, err
	}
	if repo != nil {
		d.c.logf("adopted existing ECR repository " + name)
	} else {
		mutability := types.ImageTagMutabilityMutable
		if want.immutable {
			mutability = types.ImageTagMutabilityImmutable
		}
		input := &ecr.CreateRepositoryInput{RepositoryName: &name, ImageScanningConfiguration: &types.ImageScanningConfiguration{ScanOnPush: want.scanOnPush}, ImageTagMutability: mutability}
		if d.c.tagger != nil {
			for _, tag := range d.c.tagger(entry.Name) {
				input.Tags = append(input.Tags, types.Tag{Key: awssdk.String(tag.Key), Value: awssdk.String(tag.Value)})
			}
		}
		created, err := d.c.ecr().CreateRepository(ctx, input)
		switch {
		case err == nil:
			repo = created.Repository
			d.c.logf("created ECR repository " + name)
		case isCode(err, "RepositoryAlreadyExistsException"):
			if repo, err = d.describe(ctx, name); err != nil {
				return nil, err
			}
		default:
			return nil, err
		}
	}
	if repo == nil {
		return nil, fmt.Errorf(`ECR repository "%s" could not be created or found`, name)
	}
	lifecycle, err := d.converge(ctx, name, *repo, want)
	if err != nil {
		return nil, err
	}
	return ecrOutputs(*repo, lifecycle), nil
}

func (d ecrDriver) Create(ctx context.Context, entry plan.DesiredEntry, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d ecrDriver) Update(ctx context.Context, entry plan.DesiredEntry, _ state.Entry, _ []string, _ apply.DriverContext) (apply.Outputs, error) {
	return d.ensure(ctx, entry)
}

func (d ecrDriver) Delete(ctx context.Context, current state.Entry, _ apply.DriverContext) error {
	if reason := d.Protect(current); reason != "" {
		return fmt.Errorf("%s", reason)
	}
	name := current.PhysicalName
	_, err := d.c.ecr().DeleteRepository(ctx, &ecr.DeleteRepositoryInput{RepositoryName: &name, Force: true})
	if err != nil {
		return ignoreCode(err, "RepositoryNotFoundException")
	}
	d.c.logf("deleted ECR repository " + name)
	return nil
}
