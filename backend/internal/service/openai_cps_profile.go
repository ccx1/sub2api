package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const OpenAICPSProfileExtraKey = "openai_cps_profile"

type OpenAICPSProfileSelection struct {
	Mode           string  `json:"mode,omitempty"`
	Client         string  `json:"client,omitempty"`
	Platform       string  `json:"platform,omitempty"`
	VersionMode    string  `json:"versionMode,omitempty"`
	VersionLag     *uint32 `json:"versionLag,omitempty"`
	CLIEntry       string  `json:"cliEntry,omitempty"`
	Originator     string  `json:"originator,omitempty"`
	OSType         string  `json:"osType,omitempty"`
	OSVersion      string  `json:"osVersion,omitempty"`
	Arch           string  `json:"arch,omitempty"`
	Terminal       string  `json:"terminal,omitempty"`
	CodexVersion   string  `json:"codexVersion,omitempty"`
	DesktopVersion string  `json:"desktopVersion,omitempty"`
	DesktopBuild   string  `json:"desktopBuild,omitempty"`
	UserAgent      string  `json:"userAgent,omitempty"`
}

type OpenAICPSWireProfile struct {
	Client, Originator, CodexVersion, DesktopVersion, DesktopBuild string
	OSType, OSVersion, Arch, Terminal, ExactUserAgent              string
	VerifiedAt                                                     time.Time
}

func (p OpenAICPSWireProfile) UserAgent() string {
	if p.ExactUserAgent != "" {
		return p.ExactUserAgent
	}
	ua := fmt.Sprintf("%s/%s (%s %s; %s) %s", p.Originator, p.CodexVersion, p.OSType, p.OSVersion, p.Arch, p.Terminal)
	if p.Client == "desktop" {
		ua += fmt.Sprintf(" (%s; %s)", p.Originator, p.DesktopVersion)
	}
	return ua
}

func (p OpenAICPSWireProfile) DesktopUserAgent() string {
	return fmt.Sprintf("%s/%s (%s; %s)", p.Originator, p.DesktopVersion, p.OSType, p.Arch)
}

func defaultOpenAICPSProfileSelection() OpenAICPSProfileSelection {
	return OpenAICPSProfileSelection{Client: "desktop", Platform: "macos", VersionMode: "latest"}
}

// nil 表示使用原版默认画像；空对象不是完整配置，不能悄悄补成另一种身份。
func ParseOpenAICPSProfile(value any) (OpenAICPSProfileSelection, error) {
	if value == nil {
		return defaultOpenAICPSProfileSelection(), nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return OpenAICPSProfileSelection{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var selection OpenAICPSProfileSelection
	if err = decoder.Decode(&selection); err != nil {
		return selection, fmt.Errorf("invalid CPS client profile: %w", err)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(encoded, &fields) != nil || fields == nil {
		return selection, fmt.Errorf("CPS client profile must be an object")
	}
	if _, custom := fields["mode"]; custom {
		allowed := map[string]bool{"mode": true, "userAgent": true, "originator": true, "codexVersion": true}
		if selection.Mode != "custom" {
			return selection, fmt.Errorf("invalid CPS profile mode")
		}
		for key := range fields {
			if !allowed[key] {
				return selection, fmt.Errorf("invalid custom CPS profile field: %s", key)
			}
		}
	} else if _, exactUA := fields["userAgent"]; exactUA {
		return selection, fmt.Errorf("User-Agent requires custom CPS profile mode")
	}
	for _, key := range []string{"originator", "osType", "osVersion", "arch", "terminal", "codexVersion", "desktopVersion", "desktopBuild", "cliEntry"} {
		if raw, exists := fields[key]; exists && bytes.Equal(bytes.TrimSpace(raw), []byte(`""`)) {
			return selection, fmt.Errorf("CPS profile %s cannot be empty", key)
		}
	}
	return selection, selection.Validate()
}

func ValidateOpenAICPSProfileExtra(extra map[string]any) error {
	value, exists := extra[OpenAICPSProfileExtraKey]
	if !exists {
		return nil
	}
	if value == nil {
		return fmt.Errorf("CPS client profile must be an object")
	}
	_, err := ParseOpenAICPSProfile(value)
	return err
}

func (s OpenAICPSProfileSelection) architecture() string {
	if s.Arch != "" {
		return s.Arch
	}
	if s.Platform == "macos" {
		return "arm64"
	}
	return "x86_64"
}

func (s OpenAICPSProfileSelection) originator() string {
	if s.Originator != "" {
		return s.Originator
	}
	if s.Client == "desktop" {
		return "Codex Desktop"
	}
	switch s.CLIEntry {
	case "tui":
		return "codex-tui"
	case "exec":
		return "codex_exec"
	}
	return "codex_cli_rs"
}

func (s OpenAICPSProfileSelection) wire(release OpenAICPSRelease) OpenAICPSWireProfile {
	osType, osVersion := "Mac OS", "15.7.1"
	switch s.Platform {
	case "linux":
		osType, osVersion = "Linux", "6.8.0"
	case "windows":
		osType, osVersion = "Windows", "10.0.26100"
	}
	if s.OSType != "" {
		osType = s.OSType
	}
	if s.OSVersion != "" {
		osVersion = s.OSVersion
	}
	terminal := s.Terminal
	if terminal == "" {
		terminal = "unknown"
	}
	p := OpenAICPSWireProfile{Client: s.Client, Originator: s.originator(), CodexVersion: release.CodexVersion, DesktopVersion: release.DesktopVersion, DesktopBuild: release.DesktopBuild, OSType: osType, OSVersion: osVersion, Arch: s.architecture(), Terminal: terminal, VerifiedAt: release.VerifiedAt}
	if s.CLIEntry != "" {
		entry := "codex-tui"
		if s.CLIEntry == "exec" {
			entry = "codex_exec"
		}
		p.ExactUserAgent = p.UserAgent() + fmt.Sprintf(" (%s; %s)", entry, p.CodexVersion)
	}
	return p
}

func (s OpenAICPSProfileSelection) customWire() (OpenAICPSWireProfile, error) {
	originator, version, err := parseOpenAICPSCustomIdentity(s)
	p := OpenAICPSWireProfile{Client: "cli", Originator: originator, CodexVersion: version, ExactUserAgent: s.UserAgent}
	if originator == "Codex Desktop" {
		p.Client = "desktop"
		if _, tail, found := strings.Cut(s.UserAgent, " (Codex Desktop; "); found {
			candidate := strings.TrimSuffix(tail, ")")
			if openAICPSNumericVersionPattern.MatchString(candidate) {
				p.DesktopVersion = candidate
			}
		}
	}
	_, rest, environment := strings.Cut(s.UserAgent, " (")
	known := false
	for _, name := range []string{"Codex Desktop", "codex-tui", "codex_exec", "codex_cli_rs"} {
		known = known || strings.HasPrefix(s.UserAgent, name+"/")
	}
	if environment && known {
		osArch, tail, closed := strings.Cut(rest, ") ")
		os, arch, paired := strings.Cut(osArch, "; ")
		space := strings.LastIndex(os, " ")
		if closed && paired && space > 0 && space < len(os)-1 && arch != "" {
			p.OSType = os[:space]
			p.OSVersion = os[space+1:]
			p.Arch = arch
			p.Terminal, _, _ = strings.Cut(tail, " (")
		}
	}
	return p, err
}

func parseOpenAICPSCustomIdentity(s OpenAICPSProfileSelection) (string, string, error) {
	for _, name := range []string{"Codex Desktop", "codex-tui", "codex_exec", "codex_cli_rs"} {
		if rest, ok := strings.CutPrefix(s.UserAgent, name+"/"); ok {
			version, _, _ := strings.Cut(rest, " ")
			if !openAICPSCoreVersionValid(version) {
				return "", "", fmt.Errorf("invalid CPS Core version")
			}
			if (s.Originator != "" && s.Originator != name) || (s.CodexVersion != "" && s.CodexVersion != version) {
				return "", "", fmt.Errorf("CPS companion headers conflict with User-Agent")
			}
			return name, version, nil
		}
	}
	if !openAICPSSafeHeader(s.Originator, 128) || !openAICPSCoreVersionValid(s.CodexVersion) {
		return "", "", fmt.Errorf("custom CPS User-Agent requires originator and Core version")
	}
	return s.Originator, s.CodexVersion, nil
}
