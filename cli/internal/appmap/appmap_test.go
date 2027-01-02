package appmap

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/config"
	"github.com/elaous/cloudgear/cli/internal/graph"
)

const shopConfig = `
project: "shop"
provider: "aws"
region: "us-east-1"
resource { name: "files" type: "@aws.S3" physical_name: "files" }
resource { name: "bus.default" type: "@aws.EventBus" physical_name: "default" dry: true }
resource { name: "bus.orders" type: "@aws.EventBus" physical_name: "shop-orders" }
resource { name: "table.orders" type: "@aws.DynamoDB" physical_name: "shop-orders" }
resource { name: "cache.sessions" type: "@aws.ElastiCache" physical_name: "shop-sessions" }
resource { name: "db.main" type: "@neon.Database" physical_name: "main" }
certificate { provider: "aws" domain: "api.shop.example.com" dns { provider: "aws" domain: "api.shop.example.com" zone: "shop.example.com" } }
cdn { provider: "aws" domain: "www.shop.example.com" bucket: "files" path: "/web/" }
api { provider: "aws" domain: "api.shop.example.com" }
dns_zone { provider: "aws" name: "shop.example.com" }
function {
  name: "order"
  type: "@aws.Lambda"
  physical_name: "shop-order"
  runtime: "nodejs22.x"
  source { file: "main.ts" export: "order" }
  route { method: "POST" path: "/order" }
  bundle { path: "b" sha256: "s" }
  permission { resource: "files" path: "/in/" action: "s3:GetObject" }
  permission { resource: "table.orders" action: "dynamodb:PutItem" }
  permission { resource: "bus.default" action: "events:PutEvents" }
  env { key: "CLOUDGEAR_CACHE_SESSIONS" value_from: "cache.sessions" }
  secret { service: "ssm" provider: "aws" path: "/shop" name: "TOKEN" env: "TOKEN" }
  schedule: "0 * * * *"
  event { bus: "bus.default" type: "paid" }
}
`

const billConfig = `
project: "bill"
provider: "aws"
resource { name: "files" type: "@aws.S3" physical_name: "files" dry: true }
resource { name: "bus.default" type: "@aws.EventBus" physical_name: "default" dry: true }
resource { name: "bus.orders" type: "@aws.EventBus" physical_name: "bill-orders" }
function {
  name: "charge"
  type: "@aws.Lambda"
  physical_name: "bill-charge"
  runtime: "nodejs22.x"
  source { file: "main.ts" export: "charge" }
  bundle { path: "b" sha256: "s" }
  event { bus: "bus.default" type: "order" }
  options { key: "env.SHOP" value: "https://API.shop.example.com:443/v1?x=1" }
  options { key: "env.OWNER" value: "ops@www.shop.example.com" }
  options { key: "env.SITE" value: "${SITE}" }
  options { key: "env.OTHER" value: "api.shop.example.com.evil.test" }
  policy { name: "read" document: "{\"Statement\":[{\"Effect\":\"Allow\",\"Action\":\"dynamodb:GetItem\",\"Resource\":[\"arn:aws:dynamodb:us-east-1:1:table/shop-orders/index/x\",\"arn:aws:lambda:us-east-1:1:function:shop-order\"]},{\"Effect\":\"Allow\",\"Action\":[\"s3:PutObject\"],\"Resource\":\"arn:aws:s3:::files/*\"},{\"Effect\":\"Deny\",\"Action\":\"s3:DeleteObject\",\"Resource\":\"arn:aws:s3:::files\"},{\"Effect\":\"Allow\",\"Action\":\"s3:*\",\"Resource\":\"*\"},{\"Effect\":\"Allow\",\"Action\":\"s3:*\",\"Resource\":\"arn:aws:s3:::fi*\"}]}" }
}
`

var shopCalls = graph.Data{Functions: []graph.FunctionData{{Name: "order", Calls: []graph.Call{
	{Kind: "table", Resource: "orders", Operation: "put", Count: 2, InLoop: 1},
}}}}

func app(t *testing.T, text string, data graph.Data, env map[string]string) Map {
	t.Helper()
	cfg, err := config.Read(text)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Encode(FromConfig(cfg, data))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decode(raw, func(name string) (string, bool) { v, ok := env[name]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func joined(t *testing.T) Map {
	t.Helper()
	m, err := Join([]Map{
		app(t, shopConfig, shopCalls, nil),
		app(t, billConfig, graph.Data{}, map[string]string{"SITE": "www.shop.example.com"}),
	}, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func links(m Map) []string {
	var out []string
	for _, l := range m.Links {
		line := l.From + " > " + l.To + " [" + string(l.Via) + "] " + strings.Join(l.Lines, "; ")
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

const (
	order  = "function:shop/order"
	charge = "function:bill/charge"
	files  = "blob:aws:files"
	table  = "table:aws:us-east-1:shop-orders"
	events = "bus:aws:us-east-1:default"
	api    = "api:api.shop.example.com"
)

func TestOneAppListsEveryLinkAndHowItIsKnown(t *testing.T) {
	got := links(app(t, shopConfig, shopCalls, nil))
	for _, want := range []string{
		api + " > route:shop/POST /order [configuration]",
		"route:shop/POST /order > " + order + " [configuration]",
		"schedule:shop/order 0 * * * * > " + order + " [configuration]",
		events + " > event:shop/default paid [configuration]",
		"event:shop/default paid > " + order + " [configuration]",
		order + " > " + table + " [code] put ×2, 1 in loop",
		order + " > " + files + " [permission] /in/ GetObject",
		order + " > " + events + " [code] PutEvents",
		order + " > cache:aws:us-east-1:shop-sessions [code]",
		order + " > secret:aws:ssm::/shop/TOKEN [configuration] env TOKEN",
		"cdn:www.shop.example.com > " + files + " [configuration] /web/",
		"certificate:aws::api.shop.example.com > zone:aws:shop.example.com [configuration]",
		api + " > certificate:aws::api.shop.example.com [configuration]",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(got, "\n"))
		}
	}
}

func TestJoinMergesWhatAppsShare(t *testing.T) {
	m := joined(t)
	shared := map[string]string{}
	var buses int
	for _, r := range m.Resources {
		if len(r.Apps) > 1 {
			shared[r.ID] = strings.Join(r.Apps, ",")
		}
		if r.Kind == graph.Bus {
			buses++
		}
	}
	if len(shared) != 2 || shared[files] != "shop,bill" || shared[events] != "shop,bill" {
		t.Errorf("shared = %v", shared)
	}
	if buses != 3 {
		t.Errorf("buses = %d, want each app's own orders bus apart", buses)
	}
	for _, r := range m.Resources {
		if r.ID == files && r.Dry {
			t.Error("a bucket one app creates is not dry")
		}
	}
}

func TestJoinLinksAppsByARNAndSetting(t *testing.T) {
	got := links(joined(t))
	var cross []string
	for _, l := range got {
		if strings.HasPrefix(l, charge+" > ") {
			cross = append(cross, strings.TrimPrefix(l, charge+" > "))
		}
	}
	want := []string{
		api + " [setting] env SHOP",
		"cdn:www.shop.example.com [setting] env SITE",
		table + " [permission] GetItem",
		order + " [permission] GetItem",
		files + " [permission] PutObject",
	}
	slices.Sort(cross)
	slices.Sort(want)
	if !slices.Equal(cross, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(cross, "\n"), strings.Join(want, "\n"))
	}
}

func TestJoinNotesWildcards(t *testing.T) {
	m := joined(t)
	if len(m.Notes) != 2 || !strings.Contains(m.Notes[0], `"*"`) || !strings.Contains(m.Notes[1], "fi*") {
		t.Errorf("notes = %q", m.Notes)
	}
}

func TestARNInAnotherRegionDoesNotMatch(t *testing.T) {
	m, err := Join([]Map{
		app(t, shopConfig, shopCalls, nil),
		app(t, strings.ReplaceAll(billConfig, "us-east-1:1:table", "eu-west-1:1:table"), graph.Data{}, map[string]string{"SITE": "x"}),
	}, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(links(m), charge+" > "+table+" [permission] GetItem") {
		t.Error("linked a table of another region")
	}
}

func TestJoinRejectsTwoAppsOfOneName(t *testing.T) {
	m := app(t, shopConfig, graph.Data{}, nil)
	if _, err := Join([]Map{m, m}, ""); err == nil || !strings.Contains(err.Error(), "--project") {
		t.Errorf("err = %v", err)
	}
}

func TestJoinNotesTwoOwners(t *testing.T) {
	owner := strings.ReplaceAll(billConfig, ` dry: true }
resource { name: "bus.default"`, ` }
resource { name: "bus.default"`)
	m, err := Join([]Map{app(t, shopConfig, shopCalls, nil), app(t, owner, graph.Data{}, map[string]string{"SITE": "x"})}, "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	want := `blob "files" is created by shop and bill; only one app can own it`
	if !slices.Contains(m.Notes, want) {
		t.Errorf("notes = %q", m.Notes)
	}
}

func TestDecodeFillsReferences(t *testing.T) {
	text := `project: "a" provider: "aws" resource { name: "b" type: "@aws.S3" physical_name: "${BUCKET}" }`
	m := app(t, text, graph.Data{}, map[string]string{"BUCKET": "real"})
	if m.Resources[0].Name != "real" {
		t.Errorf("name = %q", m.Resources[0].Name)
	}
	cfg, err := config.Read(text)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := Encode(FromConfig(cfg, graph.Data{}))
	if _, err := Decode(raw, func(string) (string, bool) { return "", false }); err == nil || !strings.Contains(err.Error(), "BUCKET") {
		t.Errorf("unset reference: %v", err)
	}
	if _, err := Decode([]byte(`{"version":2,"apps":["a"]}`), nil); err == nil {
		t.Error("accepted another version")
	}
}

func wellFormed(t *testing.T, doc []byte) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(string(doc)))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	for {
		if _, err := d.Token(); err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
			return
		}
	}
}

func TestDrawings(t *testing.T) {
	m := joined(t)
	svg := string(SVG(m))
	wellFormed(t, []byte(svg))
	for _, want := range []string{
		`<g class="node blob shared"><title>files (shop, bill)</title>`,
		`<g class="edge named"><title>known from setting: env SHOP</title>`,
		"known from permission",
		"a setting names it",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("svg lacks %q", want)
		}
	}
	if strings.Contains(svg, `class="node certificate`) || strings.Contains(svg, `class="node zone`) {
		t.Error("certificates and zones are drawn")
	}
	page := string(HTML(m))
	wellFormed(t, []byte(page))
	for _, want := range []string{"All apps", `id="view2"`, "bill and its neighbors", `id="arrow2"`, "url(#arrow2)", "#app2:checked~#view2"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	_, bill, _ := strings.Cut(page, `id="view2"`)
	if !strings.Contains(bill, "<title>order (shop)</title>") || strings.Contains(bill, "POST /order") {
		t.Error("an app's view holds its neighbors and no more")
	}
}

func TestPageEscapesNames(t *testing.T) {
	m := Map{Apps: []string{`<img src=x>`}, Notes: []string{"<script>"}}
	page := string(HTML(m))
	if strings.Contains(page, "<img") || strings.Contains(page, "<script>") {
		t.Errorf("unescaped:\n%s", page)
	}
}
