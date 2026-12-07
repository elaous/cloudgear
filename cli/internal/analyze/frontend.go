package analyze

// Frontend turns one language's setup code into the language-neutral Model.
type Frontend interface {
	Language() string
	// Detect says whether the front end reads the entry file, by its extension.
	Detect(entry string) bool
	Analyze(in Input) (*Model, error)
	// ProjectName is the name the language's manifest gives root; "" when it names none.
	ProjectName(root string) (string, error)
	// EnvUse lists the environment the function's code reads.
	EnvUse(fn *Function) EnvUse
}

// Input is what a front end needs to analyze one setup.
type Input struct {
	// Root is the working directory: paths in messages are relative to it.
	Root string
	// Entry is the absolute path of the setup file.
	Entry string
	// Env is the environment setup code can read.
	Env map[string]string
	// Build runs a site's build command in the project root; nil leaves it unrun.
	Build func(command, dir string) error
	// BuildArtifact builds a Go artifact before the front end checks it exists; nil leaves the artifact as it is.
	BuildArtifact func(ArtifactBuild) error
}

// ArtifactBuild asks for a Go program to be built and zipped.
type ArtifactBuild struct {
	// Root is the physical project root; every read and write of the build stays inside it.
	Root string
	// GoMod and GoSum are the verified module files; the build MUST use these, not the ones on disk.
	GoMod, GoSum []byte
	// Dir is the physical directory of the setup file, where `go build` runs.
	Dir string
	// Architecture is "x86_64" or "arm64"; empty means Lambda's default, x86_64.
	Architecture string
	// Zip is the absolute path the zip MUST be written to.
	Zip string
}

// SourceRef says where a function is declared.
type SourceRef struct {
	File   string
	Line   int
	Symbol string
}

// EnvVar is one environment variable a function reads.
type EnvVar struct {
	Required bool
	Files    []string
}

// EnvUse is the environment reached from a function, the accesses too dynamic to name, and the places the scan
// could not follow the code (`file:line: name (kind)`).
type EnvUse struct {
	Variables  map[string]EnvVar
	Dynamic    []string
	Unresolved []string
}
