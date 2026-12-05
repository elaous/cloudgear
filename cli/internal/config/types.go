// Package config decodes cloudgear.prototxt the way src/config/schema.ts does.
package config

// KV is an ordered option entry; a later duplicate key replaces the value in place.
type KV struct{ Key, Value string }

type Config struct {
	Project       string
	Provider      string
	Resource      []Resource
	Function      []Function
	Invoker       []string
	Authenticated string
	Certificate   []Certificate
	CDN           []CDN
	API           *API
	Region        string
	Mailer        []Mailer
	DNSZone       []DNSZone
}

type SecretRef struct {
	Provider string
	Service  string
	Region   string
	KMSKey   string
	Path     string
	Name     string
}

type SecretBinding struct {
	SecretRef
	Env string
	All bool
}

type DNS struct {
	Provider string
	Domain   string
	Zone     string
	Token    *SecretRef
}

type Certificate struct {
	Provider string
	Domain   string
	DNS      DNS
	Usage    string
	Region   string
	Options  []KV
}

// DNSZone is a hosted zone created and owned by cloudgear.
type DNSZone struct{ Provider, Name string }

// Mailer is mail sent from a domain, verified through the records written in its DNS zone.
type Mailer struct {
	Provider string
	Domain   string
	DNS      DNS
	// From is the default sender, an address on the domain.
	From              string
	Region            string
	MailFromSubdomain string
	DmarcPolicy       string
	ConfigurationSet  string
	Options           []KV
}

type AttachedBehavior struct {
	PathPattern string
	Behavior    string
	Position    *int
}

type AttachedOrigin struct {
	ID       string
	Origin   string
	Behavior []AttachedBehavior
}

type API struct {
	Provider      string
	Domain        string
	Certificate   string
	Via           string
	MethodRouting bool
	Options       []KV
	Attached      []AttachedOrigin
}

type CDN struct {
	Provider    string
	Domain      string
	Certificate string
	Bucket      string
	Path        string
	Options     []KV
	Attached    []AttachedOrigin
}

type Resource struct {
	Name         string
	Type         string
	PhysicalName string
	Dry          bool
	Source       string
	Region       string
	Options      []KV
}

type Source struct {
	File      string
	Export    string
	Member    string
	InputType string
}

type Route struct{ Method, Path, Name string }

type Bundle struct {
	Path    string
	SHA256  string
	Archive bool
}

type Permission struct {
	Resource string
	Path     string
	Action   []string
}

// Env is a literal value, or the physical name (or Output) of another entry.
type Env struct {
	Key       string
	Value     string
	ValueFrom string
	Output    string
	FromEntry bool
}

type QuerySchedule struct {
	Cron  string
	Query []KV
}

type Policy struct{ Name, Document string }

type EventTrigger struct{ Bus, Type, Source string }

type Function struct {
	Name                string
	Type                string
	PhysicalName        string
	Runtime             string
	MemoryMB            int
	TimeoutS            int
	Source              Source
	Route               []Route
	Bundle              Bundle
	Handler             string
	Architecture        string
	Permission          []Permission
	Env                 []Env
	ReservedConcurrency int
	Schedule            []string
	Include             []string
	PassRequest         bool
	ResponseArg         string
	Secret              []SecretBinding
	QuerySchedule       []QuerySchedule
	Policy              []Policy
	Event               []EventTrigger
	Options             []KV
}
