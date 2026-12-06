package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/attached"
	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
	"github.com/elaous/cloudgear/cli/internal/plan"
	"github.com/elaous/cloudgear/cli/internal/policyfiles"
	"github.com/elaous/cloudgear/cli/internal/providers"
	"github.com/elaous/cloudgear/cli/internal/state"
	"github.com/elaous/cloudgear/cli/internal/statestore"
)

const importUsage = "Usage: cloudgear import <name> [physical-id] | cloudgear import <type> <name> | cloudgear import --arn <arn> | cloudgear import --all"

var bucketOfResource = regexp.MustCompile(`^([^/]+)`)

// bucketOfARN is the bucket an S3 ARN names; bucketOnly refuses an object's ARN.
func bucketOfARN(arn string, bucketOnly bool) (string, error) {
	parsed, ok := apply.ParseARN(arn)
	isBucketArn := ok && parsed.Service == "s3" && parsed.Region == ""
	if bucketOnly && isBucketArn && strings.Contains(parsed.Resource, "/") {
		return "", fmt.Errorf(`"%s" names an object, not a bucket`, arn)
	}
	name := ""
	if isBucketArn {
		name = bucketOfResource.FindString(parsed.Resource)
	}
	if name == "" {
		note := ""
		if ok && strings.HasPrefix(parsed.Resource, "accesspoint/") {
			note = " (an access point's ARN does not name the bucket)"
		}
		return "", fmt.Errorf(`"%s" is not an S3 bucket ARN%s`, arn, note)
	}
	if err := config.AssertS3BucketName(name); err != nil {
		return "", err
	}
	return name, nil
}

func planFailure(err error) error {
	var unsupported *plan.Unsupported
	if errors.As(err, &unsupported) {
		return fmt.Errorf("this config needs something the Go CLI's planner does not support yet (%s)", unsupported.What)
	}
	return err
}

func warn(message string) { fmt.Fprintf(os.Stderr, "warning: %s\n", message) }

func reportAttached(configPath string, st *state.State) error {
	result, err := attached.Sync(configPath, st)
	if err != nil {
		return err
	}
	for _, message := range result.Written {
		fmt.Printf("cloudgear: %s\n", message)
	}
	for _, problem := range result.Problems {
		warn(problem)
	}
	return nil
}

func importedAs(typ, name, physical string) string {
	return fmt.Sprintf(`cloudgear: imported %s %s as "%s"`, typ, name, physical)
}

const importDone = "cloudgear: run `cloudgear plan`; imported things show as updates until `cloudgear apply` brings them in line with the config"

func runImport(opts options, args []string) (err error) {
	configPath, err := filepath.Abs(opts.config)
	if err != nil {
		return err
	}
	workDir := filepath.Join(filepath.Dir(configPath), ".cloudgear")
	statePath := filepath.Join(workDir, "state.json")
	var remote *statestore.S3Store
	ctx := context.Background()
	if url := stateLocation(opts.state); url != "" {
		if remote, err = openS3Store(ctx, url, statePath); err != nil {
			return err
		}
	}
	handle, err := statestore.Hold(remote, statestore.LockRequest{Command: strings.Join(append([]string{"import"}, args...), " ")}, statestore.HoldOptions{})
	if err != nil {
		return err
	}
	defer handle.Release()
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	local := statestore.LocalStore{File: statePath}
	var st *state.State
	if remote != nil {
		if st, _, err = remote.Load(ctx, cfg.Project, cfg.Provider); err != nil {
			return err
		}
		if remote.UnpushedLocalEntries > 0 && !opts.allowEmptyRemote {
			return fmt.Errorf("The local state holds %d entries but %s holds none, so this would plan to create everything again. Run `cloudgear state push` to upload the local state, or pass --allow-empty-remote to start from an empty state", remote.UnpushedLocalEntries, remote.Describe())
		}
	} else if st, err = local.Load(cfg.Project, cfg.Provider); err != nil {
		return err
	}
	if err := assertNoUnsavedState(workDir, opts.ignoreUnsaved); err != nil {
		return err
	}
	save := saver(handle.Context, remote, local, workDir)
	buildDrivers := func(actions []plan.Action) (apply.Drivers, error) {
		needed, err := apply.ProvidersNeeded(actions, providers.ProviderOfType)
		if err != nil {
			return nil, err
		}
		env, err := driverEnv(opts, cfg, configPath)
		if err != nil {
			return nil, err
		}
		return apply.BuildDrivers(handle.Context, needed, env)
	}
	return importThings(handle.Context, opts, args, configPath, cfg, st, save, buildDrivers)
}

func importThings(ctx context.Context, opts options, args []string, configPath string, cfg *config.Config, st *state.State, save func(*state.State) error, buildDrivers func([]plan.Action) (apply.Drivers, error)) error {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	first, second, third := arg(0), arg(1), arg(2)
	policyDir := opts.writePolicies
	if opts.hasWritePolicies && strings.TrimSpace(policyDir) == "" {
		return errors.New("--write-policies needs a directory")
	}
	var policyErrors []string
	// Written after the import is saved and reported: a file that cannot be written must not hide that the import worked.
	writePoliciesAfter := func(files []apply.AdoptFile) {
		list := make([]policyfiles.File, len(files))
		for i, f := range files {
			list[i] = policyfiles.File{Path: f.Path, Content: f.Content}
		}
		if policyDir != "" && len(list) > 0 {
			if _, err := policyfiles.Plan(policyDir, list); err != nil {
				policyErrors = append(policyErrors, err.Error())
				return
			}
		}
		if err := policyfiles.Write(policyDir, list, func(line string) { fmt.Println(line) }); err != nil {
			policyErrors = append(policyErrors, err.Error())
		}
	}
	policyFailure := func() error {
		if len(policyErrors) > 0 {
			return fmt.Errorf("The policy files could not be written: %s", strings.Join(policyErrors, "; "))
		}
		return nil
	}

	if !opts.all && first == "" && !opts.hasArn {
		return errors.New(importUsage)
	}
	if opts.hasArn && !strings.HasPrefix(opts.arn, "arn:") {
		return fmt.Errorf(`--arn "%s" is not an ARN`, opts.arn)
	}
	arnType := ""
	if opts.arn != "" {
		var err error
		if arnType, err = apply.TypeOfARN(opts.arn); err != nil {
			return err
		}
	}
	arnBucket := ""
	if !opts.all && first == "" && arnType == "@aws.S3" {
		var err error
		if arnBucket, err = bucketOfARN(opts.arn, true); err != nil {
			return err
		}
	}
	var blobs []config.Resource
	for _, r := range cfg.Resource {
		if providers.IsBlobType(r.Type) {
			blobs = append(blobs, r)
		}
	}
	// The ARN names the physical bucket; the config name only when nothing matches.
	var byARN []config.Resource
	if arnBucket != "" {
		for _, r := range blobs {
			if r.PhysicalName == arnBucket {
				byARN = append(byARN, r)
			}
		}
		if len(byARN) == 0 {
			for _, r := range blobs {
				if r.Name == arnBucket {
					byARN = append(byARN, r)
				}
			}
		}
	}
	if len(byARN) > 1 {
		names := make([]string, len(byARN))
		for i, r := range byARN {
			names[i] = r.Name
		}
		return fmt.Errorf("%s fits several resources (%s); say which: cloudgear import <name> --arn <arn>", opts.arn, strings.Join(names, ", "))
	}
	var bucket *config.Resource
	if !opts.all && first != "" && !strings.HasPrefix(first, "@") {
		for i := range blobs {
			if blobs[i].Name == first {
				bucket = &blobs[i]
				break
			}
		}
	} else if len(byARN) == 1 {
		bucket = &byARN[0]
	}
	if arnBucket != "" && bucket == nil {
		return fmt.Errorf("No bucket named \"%s\" is in %s; run `cloudgear plan` to see the names", arnBucket, opts.config)
	}
	if bucket != nil {
		return importBucket(ctx, opts, cfg, st, save, buildDrivers, *bucket, first, arnType, second, third, policyDir, writePoliciesAfter, policyFailure)
	}

	typed := ""
	name := first
	if strings.HasPrefix(first, "@") {
		typed, name = first, second
	}
	if typed != "" && arnType != "" && typed != arnType {
		return fmt.Errorf("%s is a %s ARN, not a %s one", opts.arn, arnType, typed)
	}
	if opts.all && first != "" {
		return errors.New("cloudgear import --all takes no name")
	}
	if opts.all && opts.arn != "" {
		return errors.New("--arn names one thing; it cannot be used with --all")
	}
	if typed != "" && name == "" {
		return fmt.Errorf("Usage: cloudgear import %s <name>", typed)
	}
	extraArg := second
	if typed != "" {
		extraArg = third
	}
	if !opts.all && extraArg != "" {
		return errors.New("A physical id can only be given for a bucket from the config's resources; other things are found by name")
	}
	planned, err := plan.Plan(cfg, st)
	if err != nil {
		return planFailure(err)
	}
	if opts.arn != "" && first == "" {
		var typedActions []plan.Action
		for _, a := range planned {
			if a.Type == arnType {
				typedActions = append(typedActions, a)
			}
		}
		deployers, err := buildDrivers(typedActions)
		if err != nil {
			return err
		}
		found := apply.AdoptByARN(ctx, planned, st, deployers, arnType, opts.arn, policyDir != "")
		if err := save(st); err != nil {
			return err
		}
		if err := reportAttached(configPath, st); err != nil {
			return err
		}
		for _, item := range found.Adopted {
			fmt.Printf("cloudgear: imported %s\n", item)
		}
		for _, note := range found.Notes {
			warn(note)
		}
		writePoliciesAfter(found.Files)
		if len(found.Adopted) == 0 && len(found.Files) == 0 {
			detail := ""
			if len(found.Failed) > 0 {
				detail = ":\n  " + strings.Join(found.Failed, "\n  ")
			}
			return fmt.Errorf("No %s in %s fits %s%s", arnType, opts.config, opts.arn, detail)
		}
		fmt.Println(importDone)
		return policyFailure()
	}
	wantedType := typed
	if wantedType == "" {
		wantedType = arnType
	}
	selected := func(a plan.Action) bool {
		return opts.all || (a.Name == name && (wantedType == "" || a.Type == wantedType))
	}
	var chosen []plan.Action
	for _, a := range planned {
		if selected(a) {
			chosen = append(chosen, a)
		}
	}
	if !opts.all {
		if len(chosen) == 0 {
			of := ""
			if wantedType != "" {
				of = " of type " + wantedType
			}
			return fmt.Errorf("Nothing named \"%s\"%s is in %s; run `cloudgear plan` to see the names", name, of, opts.config)
		}
		if len(chosen) > 1 {
			types := make([]string, len(chosen))
			for i, a := range chosen {
				types[i] = a.Type
			}
			return fmt.Errorf("\"%s\" names several things (%s); say which: cloudgear import <type> %s", name, strings.Join(types, ", "), name)
		}
	}
	deployers, err := buildDrivers(chosen)
	if err != nil {
		return err
	}
	hint := apply.AdoptHint{ARN: opts.arn, ExportPolicies: policyDir != ""}
	result := apply.AdoptEntries(ctx, planned, st, deployers, selected, hint)
	if err := save(st); err != nil {
		return err
	}
	if err := reportAttached(configPath, st); err != nil {
		return err
	}
	for _, item := range result.Adopted {
		fmt.Printf("cloudgear: imported %s\n", item)
	}
	for _, note := range result.Notes {
		warn(note)
	}
	writePoliciesAfter(result.Files)
	if opts.all {
		for _, item := range result.Missing {
			fmt.Printf("cloudgear: not found in the cloud, apply will create it: %s\n", item)
		}
		if len(result.Skipped) > 0 {
			fmt.Printf("cloudgear: skipped (already in state, or cannot be imported): %s\n", strings.Join(result.Skipped, ", "))
		}
	}
	if len(result.Adopted) > 0 {
		fmt.Println(importDone)
	}
	if err := policyFailure(); err != nil {
		return err
	}
	if len(result.Failed) > 0 {
		return fmt.Errorf("These could not be imported (the rest were saved):\n  %s", strings.Join(result.Failed, "\n  "))
	}
	if !opts.all && len(result.Missing) > 0 {
		return fmt.Errorf("%s was not found in the cloud", result.Missing[0])
	}
	if !opts.all && len(result.Skipped) > 0 && len(result.Files) == 0 {
		return fmt.Errorf("%s is already in state or cannot be imported", result.Skipped[0])
	}
	return nil
}

// importBucket records a bucket from the config's resources as imported; it asks the cloud for nothing.
func importBucket(ctx context.Context, opts options, cfg *config.Config, st *state.State, save func(*state.State) error, buildDrivers func([]plan.Action) (apply.Drivers, error), bucket config.Resource, first, arnType, second, third, policyDir string, writePoliciesAfter func([]apply.AdoptFile), policyFailure func() error) error {
	key := state.Key(bucket.Type, bucket.Name)
	if existing, ok := st.Lookup(key); ok && !existing.Imported {
		return fmt.Errorf("%s %s is already managed by cloudgear; destroy it before importing another", bucket.Type, bucket.Name)
	}
	if opts.arn != "" && second != "" {
		return errors.New("Give the bucket's ARN with --arn or as the second argument, not both")
	}
	if third != "" {
		return errors.New("Usage: cloudgear import <bucket> [physical-id | arn]")
	}
	if first != "" && arnType != "" && arnType != "@aws.S3" {
		return fmt.Errorf(`%s is not a bucket ARN, but "%s" is a bucket`, opts.arn, first)
	}
	given := opts.arn
	if given == "" {
		given = second
	}
	physical := bucket.PhysicalName
	if strings.HasPrefix(given, "arn:") {
		var err error
		if physical, err = bucketOfARN(given, false); err != nil {
			return err
		}
	} else if given != "" {
		physical = given
	}
	if err := config.AssertS3BucketName(physical); err != nil {
		return err
	}
	st.Put(state.Entry{Key: key, Kind: "resource", Type: bucket.Type, Name: bucket.Name, PhysicalName: physical, Imported: true, Spec: jsonx.Object{}.Set("physical_name", jsonx.String(physical)), Outputs: jsonx.Object{}})
	if err := save(st); err != nil {
		return err
	}
	fmt.Println(importedAs(bucket.Type, bucket.Name, physical))
	if policyDir == "" {
		return nil
	}
	// The bucket policy is read from the bucket that was named, under its physical name.
	planned, err := plan.Plan(cfg, state.New(st.Project, st.Provider))
	if err != nil {
		return planFailure(err)
	}
	var only []plan.Action
	for _, a := range planned {
		if a.Key == key && a.Desired != nil {
			renamed := *a.Desired
			renamed.PhysicalName = physical
			a.Desired = &renamed
		}
		only = append(only, a)
	}
	planned = only
	var mine []plan.Action
	for _, a := range planned {
		if a.Key == key {
			mine = append(mine, a)
		}
	}
	deployers, err := buildDrivers(mine)
	if err != nil {
		return err
	}
	scratch := state.New(st.Project, st.Provider)
	exported := apply.AdoptEntries(ctx, planned, scratch, deployers, func(a plan.Action) bool { return a.Key == key }, apply.AdoptHint{ExportPolicies: true})
	for _, note := range exported.Notes {
		warn(note)
	}
	for _, item := range exported.Failed {
		warn(item)
	}
	writePoliciesAfter(exported.Files)
	return policyFailure()
}
