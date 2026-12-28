package cost

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

const (
	hoursPerMonth   = 730
	million         = 1e6
	defaultMemory   = 256
	amiRootGiB      = 8
	rdsStorageGiB   = 20
	freeRetainHours = 24
	freeStorageMB   = 512
)

type Report struct {
	PriceBook   PriceBook   `json:"priceBook"`
	Assumptions Assumptions `json:"assumptions"`
	// FixedMonthly is billed whatever the traffic.
	FixedMonthly      []Line         `json:"fixedMonthly"`
	FixedMonthlyTotal float64        `json:"fixedMonthlyTotal"`
	PerMillion        []FunctionCost `json:"perMillionInvocations"`
	NotPriced         []Unpriced     `json:"notPriced"`
	Warnings          []string       `json:"warnings,omitempty"`
}

type PriceBook struct {
	Region    string `json:"region"`
	Effective string `json:"effective"`
	Currency  string `json:"currency"`
}

type Assumptions struct {
	DurationMs      float64 `json:"durationMs"`
	HoursPerMonth   int     `json:"hoursPerMonth"`
	FreeTierApplied bool    `json:"freeTierApplied"`
}

type Line struct {
	Resource string  `json:"resource"`
	Type     string  `json:"type"`
	USD      float64 `json:"usd"`
	Detail   string  `json:"detail"`
}

type FunctionCost struct {
	Function  string   `json:"function"`
	InvokedBy []string `json:"invokedBy"`
	USD       float64  `json:"usd"`
	Parts     []Part   `json:"parts"`
	// Loops are calls priced once that run once per iteration.
	Loops     []string `json:"loops,omitempty"`
	Uncounted []string `json:"uncounted,omitempty"`
	// AllSites says one artifact serves several triggers, so every call site is counted for each.
	AllSites bool `json:"countsAllCallSites,omitempty"`
}

type Part struct {
	Item string  `json:"item"`
	USD  float64 `json:"usd"`
}

type Unpriced struct {
	Resource string `json:"resource"`
	Reason   string `json:"reason"`
}

type estimator struct {
	book     Book
	report   Report
	types    map[string]string
	duration float64
}

// Estimate prices the fixed resources per month and each function per million invocations.
func Estimate(cfg *config.Config, data graph.Data, book Book, durationMs float64) (Report, error) {
	e := &estimator{
		book:     book,
		duration: durationMs,
		types:    map[string]string{},
		report: Report{
			PriceBook:    PriceBook{Region: book.Region, Effective: book.Effective, Currency: "USD"},
			Assumptions:  Assumptions{DurationMs: durationMs, HoursPerMonth: hoursPerMonth},
			FixedMonthly: []Line{},
			PerMillion:   []FunctionCost{},
			NotPriced:    []Unpriced{},
		},
	}
	for _, r := range cfg.Resource {
		e.types[r.Name] = r.Type
		e.resource(r)
	}
	for _, z := range cfg.DNSZone {
		e.fixed("zone "+z.Name, "@"+z.Provider+".Route53Zone", book.USD["route53.zoneMonth"], "1 hosted zone; records and queries not included")
	}
	for _, m := range cfg.Mailer {
		e.skip("mailer "+m.Domain, "billed per recipient")
	}
	for _, c := range cfg.CDN {
		e.skip("cdn "+c.Domain, "requests and data transfer depend on traffic")
	}
	e.secretStorage(cfg)

	calls := make(map[string]graph.FunctionData, len(data.Functions))
	for _, f := range data.Functions {
		calls[f.Name] = f
	}
	for _, fn := range cfg.Function {
		if fn.Type != "@aws.Lambda" {
			e.skip("function "+fn.Name, "only AWS is priced")
			continue
		}
		f, ok := calls[fn.Name]
		if !ok {
			return Report{}, fmt.Errorf("the graph has no function %q; run `cloudgear generate` again", fn.Name)
		}
		e.function(cfg, fn, f)
		if mb, err := strconv.Atoi(option(fn.Options, "ephemeral_storage_mb", "")); err == nil && mb > freeStorageMB {
			e.skip("function "+fn.Name+" storage", "ephemeral storage over 512 MB is billed extra")
		}
		if option(fn.Options, "tracing", "") == "Active" {
			e.skip("function "+fn.Name+" tracing", "X-Ray traces are billed extra")
		}
	}

	e.regions(cfg)
	total := 0.0
	for _, l := range e.report.FixedMonthly {
		total += l.USD
	}
	e.report.FixedMonthlyTotal = round(total)
	return e.report, nil
}

func (e *estimator) fixed(resource, typ string, usd float64, detail string) {
	e.report.FixedMonthly = append(e.report.FixedMonthly, Line{Resource: resource, Type: typ, USD: round(usd), Detail: detail})
}

func (e *estimator) skip(resource, reason string) {
	e.report.NotPriced = append(e.report.NotPriced, Unpriced{Resource: resource, Reason: reason})
}

func option(options []config.KV, key, fallback string) string {
	for _, kv := range options {
		if kv.Key == key && kv.Value != "" {
			fallback = kv.Value
		}
	}
	return fallback
}

func (e *estimator) resource(r config.Resource) {
	usd := e.book.USD
	if r.Dry {
		e.skip(r.Name, "dry: this app does not create it")
		return
	}
	switch r.Type {
	case "@aws.ElastiCache":
		engine, size := option(r.Options, "engine", "valkey"), option(r.Options, "size", "micro")
		price, ok := usd["elasticache."+engine+".cache.t4g."+size+".hour"]
		if !ok {
			e.skip(r.Name, "no price for "+engine+" "+size)
			return
		}
		e.fixed(r.Name, r.Type, price*hoursPerMonth, "1 cache.t4g."+size+" node, "+engine)
	case "@aws.EC2":
		size := option(r.Options, "size", "micro")
		price, ok := usd["ec2.t4g."+size+".hour"]
		if !ok {
			e.skip(r.Name, "no price for size "+size)
			return
		}
		total, detail := price*hoursPerMonth, "1 t4g."+size+" instance"
		disk, err := strconv.Atoi(option(r.Options, "disk_gb", ""))
		if err != nil && option(r.Options, "image", "") == "" {
			disk, err = amiRootGiB, nil
		}
		if err == nil {
			total += float64(disk) * usd["ec2.gp3.gbMonth"]
			detail += fmt.Sprintf(", %d GiB gp3 disk", disk)
		} else {
			e.skip(r.Name+" disk", "the image sets its size")
		}
		e.fixed(r.Name, r.Type, total, detail)
		e.skip(r.Name+" network", "public IPv4 address, if assigned, and data transfer")
	case "@aws.RDS":
		size := option(r.Options, "size", "micro")
		price, ok := usd["rds.db.t4g."+size+".hour"]
		if !ok {
			e.skip(r.Name, "no price for size "+size)
			return
		}
		e.fixed(r.Name, r.Type, price*hoursPerMonth+rdsStorageGiB*usd["rds.gp3.gbMonth"]+usd["secretsmanager.secretMonth"],
			fmt.Sprintf("1 db.t4g.%s PostgreSQL instance, %d GiB gp3, its master secret; storage growth not included", size, rdsStorageGiB))
	case "@aws.Kinesis":
		if option(r.Options, "mode", "provisioned") == "on-demand" {
			e.fixed(r.Name, r.Type, usd["kinesis.onDemandStreamHour"]*hoursPerMonth, "1 on-demand stream")
			e.skip(r.Name+" data", "billed per GB written and read")
		} else {
			shards, err := strconv.Atoi(option(r.Options, "shards", "1"))
			if err != nil || shards < 1 {
				shards = 1
			}
			e.fixed(r.Name, r.Type, float64(shards)*usd["kinesis.shardHour"]*hoursPerMonth, fmt.Sprintf("%d provisioned shard(s)", shards))
			e.skip(r.Name+" records", "billed per record written")
		}
		if hours, err := strconv.Atoi(option(r.Options, "retention_hours", "")); err == nil && hours > freeRetainHours {
			e.skip(r.Name+" retention", "retention over 24 hours is billed extra")
		}
	case "@aws.S3":
		e.skip(r.Name, "storage and data transfer depend on the data")
	case "@aws.DynamoDB":
		e.skip(r.Name, "storage depends on the data")
	case "@aws.ECR":
		e.skip(r.Name, "storage depends on the images")
	case "@aws.Certificate":
	default:
		if strings.HasPrefix(r.Type, "@aws.") {
			e.skip(r.Name, "not priced yet")
		} else {
			e.skip(r.Name, "only AWS is priced")
		}
	}
}

// secretStorage counts Secrets Manager secrets; standard SSM parameters are free.
func (e *estimator) secretStorage(cfg *config.Config) {
	named, open := map[string]bool{}, map[string]bool{}
	add := func(ref config.SecretRef, all bool) {
		if ref.Service != "secretsmanager" {
			return
		}
		suffix := ""
		if ref.Region != "" && ref.Region != cfg.Region {
			suffix = " in " + ref.Region
		}
		if all || ref.Name == "" {
			open[ref.Path+suffix] = true
		} else {
			named[ref.Path+"/"+ref.Name+suffix] = true
		}
	}
	for _, fn := range cfg.Function {
		for _, b := range fn.Secret {
			add(b.SecretRef, b.All)
		}
	}
	for _, c := range cfg.Certificate {
		if c.DNS.Token != nil {
			add(*c.DNS.Token, false)
		}
	}
	for _, m := range cfg.Mailer {
		if m.DNS.Token != nil {
			add(*m.DNS.Token, false)
		}
	}
	for _, name := range sortedKeys(named) {
		e.fixed("secret "+name, "@aws.SecretsManager", e.book.USD["secretsmanager.secretMonth"], "1 secret")
	}
	for _, path := range sortedKeys(open) {
		e.skip("secrets under "+path, "their number is not in the config")
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func (e *estimator) function(cfg *config.Config, fn config.Function, data graph.FunctionData) {
	usd := e.book.USD
	c := FunctionCost{Function: fn.Name, InvokedBy: []string{}, Parts: []Part{}}
	for _, r := range fn.Route {
		c.InvokedBy = append(c.InvokedBy, r.Method+" "+r.Path)
	}
	for _, s := range fn.Schedule {
		c.InvokedBy = append(c.InvokedBy, "schedule "+s)
	}
	for _, q := range fn.QuerySchedule {
		c.InvokedBy = append(c.InvokedBy, "schedule "+q.Cron)
	}
	for _, ev := range fn.Event {
		c.InvokedBy = append(c.InvokedBy, "event "+ev.Bus+" "+ev.Type)
	}
	c.AllSites = len(c.InvokedBy) > 1 && len(data.Calls) > 0 && !strings.HasPrefix(fn.Runtime, "nodejs")

	total := 0.0
	add := func(item string, price float64) {
		total += price
		c.Parts = append(c.Parts, Part{Item: item, USD: round(price)})
	}
	if len(fn.Route) > 0 && cfg.API != nil {
		if cfg.API.Via == "cloudfront" {
			add("CloudFront HTTPS requests (US rate)", million*usd["cloudfront.httpsRequest"])
			if cfg.API.MethodRouting {
				add("CloudFront Function executions", million*usd["cloudfront.functionExecution"])
			}
		} else {
			add("HTTP API requests", million*usd["httpapi.request"])
		}
	}
	add("Lambda requests", million*usd["lambda.request"])
	memory := fn.MemoryMB
	if memory <= 0 {
		memory = defaultMemory
	}
	arch := "x86_64"
	if fn.Architecture == "arm64" {
		arch = "arm64"
	}
	add(fmt.Sprintf("Lambda compute, %d MB %s for %g ms", memory, arch, e.duration),
		million*float64(memory)/1024*e.duration/1000*usd["lambda.gbSecond."+arch])

	c.Uncounted = append(c.Uncounted, data.Uncounted...)
	for _, call := range data.Calls {
		label := call.Kind + " " + call.Operation + " " + call.Resource
		key, what, free := e.callPrice(fn, call)
		switch {
		case key != "":
			add(fmt.Sprintf("%s on %s, %d per invocation (%s)", what, call.Resource, call.Count, call.Operation), float64(call.Count)*million*usd[key])
		case !free:
			c.Uncounted = append(c.Uncounted, label+" has no price")
		}
		if call.InLoop > 0 {
			c.Loops = append(c.Loops, fmt.Sprintf("%s: %d of %d call sites repeat (%s)", label, call.InLoop, call.Count, strings.Join(call.LoopSites, ", ")))
		}
	}
	c.USD = round(total)
	e.report.PerMillion = append(e.report.PerMillion, c)
}

// callPrice returns the price key of one call, or says that the call is free.
func (e *estimator) callPrice(fn config.Function, call graph.Call) (key, what string, free bool) {
	switch call.Kind {
	case "blob":
		if e.types[call.Resource] != "@aws.S3" {
			return "", "", false
		}
		switch call.Operation {
		case "put", "list":
			return "s3.write", "S3 PUT or LIST requests", false
		case "get", "getText", "getJson", "exists":
			return "s3.read", "S3 GET requests", false
		case "delete":
			return "", "", true
		}
	case "table":
		switch call.Operation {
		case "get", "query":
			return "dynamodb.read", "DynamoDB read units", false
		case "put", "delete":
			return "dynamodb.write", "DynamoDB write units", false
		}
	case "secret":
		if call.Operation != "get" {
			return "", "", false
		}
		if loadedAtStart(fn.Secret, call.Resource) {
			return "", "", true
		}
		if secretService(fn.Secret, call.Resource) == "secretsmanager" {
			return "secretsmanager.request", "Secrets Manager requests", false
		}
		return "kms.request", "KMS decrypts for SSM reads", false
	}
	return "", "", false
}

// loadedAtStart says get reads the environment, not the store.
func loadedAtStart(bindings []config.SecretBinding, resource string) bool {
	for _, b := range bindings {
		if b.All && strings.HasPrefix(resource, b.Path+"/") {
			return true
		}
		if b.Env != "" && b.Env == b.Name && b.Path+"/"+b.Name == resource {
			return true
		}
	}
	return false
}

// secretService falls back to the function's only service when a path does not match.
func secretService(bindings []config.SecretBinding, resource string) string {
	only, mixed := "", false
	for _, b := range bindings {
		if b.Path+"/"+b.Name == resource || (b.Name == "" || b.All) && strings.HasPrefix(resource, b.Path+"/") {
			return b.Service
		}
		mixed = mixed || (only != "" && only != b.Service)
		only = b.Service
	}
	if mixed {
		return ""
	}
	return only
}

func (e *estimator) regions(cfg *config.Config) {
	other := map[string]bool{}
	note := func(region string) {
		if region != "" && region != e.book.Region {
			other[region] = true
		}
	}
	note(cfg.Region)
	for _, r := range cfg.Resource {
		if strings.HasPrefix(r.Type, "@aws.") {
			note(r.Region)
		}
	}
	for _, region := range sortedKeys(other) {
		e.report.Warnings = append(e.report.Warnings, fmt.Sprintf("prices are for %s; the config also uses %s", e.book.Region, region))
	}
}

// round keeps four decimals.
func round(v float64) float64 { return math.Round(v*1e4) / 1e4 }
