package project

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
)

type Project struct {
	Exclude   []string          `json:"exclude,omitempty"`
	Version   int               `json:"version"`
	Name      string            `json:"name"`
	Package   string            `json:"package"`
	Variables map[string]string `json:"variables,omitempty"`
	Build     Flags             `json:"build,omitzero"`
	Overrides []Override        `json:"overrides,omitempty"`
	Platforms []Platform        `json:"platforms"`
}

type Platform struct {
	ID      string   `json:"id"`
	Type    string   `json:"type"`
	Targets []string `json:"targets,omitempty"`
	Format  string   `json:"format,omitempty"`
	Output  string   `json:"output"`
	Changes
	Overrides    []Override `json:"overrides,omitempty"`
	JavaPackage  string     `json:"java_package,omitempty"`
	LibName      string     `json:"lib_name,omitempty"`
	MinSDK       int        `json:"min_sdk,omitempty"`
	NDKVersion   string     `json:"ndk_version,omitempty"`
	Group        string     `json:"group,omitempty"`
	ArtifactID   string     `json:"artifact_id,omitempty"`
	Version      string     `json:"version,omitempty"`
	IOSVersion   string     `json:"ios_version,omitempty"`
	MacOSVersion string     `json:"macos_version,omitempty"`
	TVOSVersion  string     `json:"tvos_version,omitempty"`
	Namespace    string     `json:"namespace,omitempty"`
	Entrypoint   string     `json:"entrypoint,omitempty"`
	PackageID    string     `json:"package_id,omitempty"`
}

type Flags struct {
	Tags     []string          `json:"tags,omitempty"`
	LDFlags  string            `json:"ldflags,omitempty"`
	GCFlags  string            `json:"gcflags,omitempty"`
	Trimpath bool              `json:"trimpath"`
	BuildVCS *bool             `json:"buildvcs,omitempty"`
	Overlay  map[string]string `json:"overlay,omitempty"`
}

type Override struct {
	Match Match `json:"match"`
	Changes
}

type Match struct {
	OS        string `json:"os,omitempty"`
	Arch      string `json:"arch,omitempty"`
	Simulator *bool  `json:"simulator,omitempty"`
	Debug     *bool  `json:"debug,omitempty"`
}

type Changes struct {
	TagsAppend    []string          `json:"tags_append,omitempty"`
	TagsRemove    []string          `json:"tags_remove,omitempty"`
	LDFlagsAppend string            `json:"ldflags_append,omitempty"`
	GCFlagsAppend string            `json:"gcflags_append,omitempty"`
	Trimpath      *bool             `json:"trimpath,omitempty"`
	Overlay       map[string]string `json:"overlay,omitempty"`
}

type Job struct {
	Exclude  []string `json:"exclude,omitempty"`
	Name     string   `json:"name"`
	Dir      string   `json:"package"`
	Platform Platform `json:"platform"`
	Builds   []Build  `json:"builds"`
	Rebuild  bool     `json:"-"`
}

func (j *Job) BuildMode() string {
	if j.Platform.Type == "apple" {
		return "c-archive"
	}
	return "c-shared"
}

type Build struct {
	Target     Target   `json:"target"`
	CgoLDFLAGS []string `json:"-"`
	Flags
}

type Target struct {
	OS        string
	Arch      string
	Simulator bool
}

func (t Target) String() string {
	if t.Simulator {
		return t.OS + "/simulator/" + t.Arch
	}
	return t.OS + "/" + t.Arch
}

func (t Target) MarshalText() ([]byte, error) {
	return []byte(t.String()), nil
}

func (t Target) within(filter string) bool {
	name := t.String()
	return name == filter || strings.HasPrefix(name, filter+"/")
}

func (m Match) matches(target Target, debug bool) bool {
	return (m.OS == "" || m.OS == target.OS) &&
		(m.Arch == "" || m.Arch == target.Arch) &&
		(m.Simulator == nil || *m.Simulator == target.Simulator) &&
		(m.Debug == nil || *m.Debug == debug)
}

func (f *Flags) apply(c Changes) {
	f.Tags = slices.DeleteFunc(f.Tags, func(tag string) bool { return slices.Contains(c.TagsRemove, tag) })
	for _, tag := range c.TagsAppend {
		if !slices.Contains(f.Tags, tag) {
			f.Tags = append(f.Tags, tag)
		}
	}
	if c.LDFlagsAppend != "" {
		f.LDFlags = strings.TrimSpace(f.LDFlags + " " + c.LDFlagsAppend)
	}
	if c.GCFlagsAppend != "" {
		f.GCFlags = strings.TrimSpace(f.GCFlags + " " + c.GCFlagsAppend)
	}
	if c.Trimpath != nil {
		f.Trimpath = *c.Trimpath
	}
	maps.Copy(f.Overlay, c.Overlay)
}

func (f Flags) BuildFlags() []string {
	var args []string
	if len(f.Tags) > 0 {
		args = append(args, "-tags="+strings.Join(f.Tags, ","))
	}
	if f.Trimpath {
		args = append(args, "-trimpath")
	}
	if f.BuildVCS != nil {
		args = append(args, "-buildvcs="+strconv.FormatBool(*f.BuildVCS))
	}
	if f.GCFlags != "" {
		args = append(args, "-gcflags="+f.GCFlags)
	}
	if f.LDFlags != "" {
		args = append(args, "-ldflags="+f.LDFlags)
	}
	return args
}

func WriteOverlay(path string, replace map[string]string) error {
	content, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o644)
}

func (p Platform) Binding() string {
	if p.Type == "apple" {
		return "swift"
	}
	return p.Type
}
