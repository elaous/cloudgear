package aws

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ecr"
	ecrtypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/elaous/cloudgear/cli/internal/apply"
)

func TestECRAdoptReturnsNilWhenTheRepositoryIsMissing(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeRepositories"] = func(any) (any, error) { return nil, apiErr("RepositoryNotFoundException", "no") }
	got, err := ecrDriver{h.c}.Adopt(context.Background(), ecrEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestECRAdoptRecordsADifferingRepositoryWithANote(t *testing.T) {
	h := edgeHarness(t)
	h.cloud.on["DescribeRepositories"] = func(any) (any, error) {
		return &ecr.DescribeRepositoriesOutput{Repositories: []ecrtypes.Repository{{RepositoryArn: s("arn:r"), RepositoryUri: s("u"), ImageTagMutability: ecrtypes.ImageTagMutabilityImmutable}}}, nil
	}
	h.cloud.on["GetLifecyclePolicy"] = func(any) (any, error) { return nil, apiErr("LifecyclePolicyNotFoundException", "no") }
	got, err := ecrDriver{h.c}.Adopt(context.Background(), ecrEntry(), fakeContext{}, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "shop-images") {
		t.Fatal(got.Notes)
	}
	for _, call := range strings.Split(h.cloud.callList(), ",") {
		if strings.HasPrefix(call, "Put") || strings.HasPrefix(call, "Create") || strings.HasPrefix(call, "Delete") {
			t.Fatal("adopt wrote: ", call)
		}
	}
}
