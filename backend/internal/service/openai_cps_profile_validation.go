package service

import (
	"fmt"
	"regexp"
	"strings"
)

var openAICPSCoreVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
var openAICPSNumericVersionPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)+$`)
var openAICPSBuildPattern = regexp.MustCompile(`^[0-9]+$`)

func openAICPSCoreVersionValid(value string) bool {
	if len(value) > 64 {
		return false
	}
	match := openAICPSCoreVersionPattern.FindStringSubmatch(value)
	if match == nil {
		return false
	}
	for _, part := range strings.Split(match[4], ".") {
		if len(part) > 1 && part[0] == '0' && openAICPSBuildPattern.MatchString(part) {
			return false
		}
	}
	return true
}

func openAICPSSafeHeader(value string, max int) bool {
	if value == "" || len(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, b := range []byte(value) {
		if b < 32 || b > 126 {
			return false
		}
	}
	return true
}

func (s OpenAICPSProfileSelection) Validate() error {
	invalid := fmt.Errorf("invalid CPS client profile fields or version combination")
	if s.Mode != "" {
		if s.Mode != "custom" || s.Client != "" || s.Platform != "" || s.VersionMode != "" || s.VersionLag != nil || s.CLIEntry != "" || s.OSType != "" || s.OSVersion != "" || s.Arch != "" || s.Terminal != "" || s.DesktopVersion != "" || s.DesktopBuild != "" {
			return invalid
		}
		if !openAICPSSafeHeader(s.UserAgent, 4096) {
			return fmt.Errorf("CPS User-Agent must be single-line ASCII, 1-4096 bytes")
		}
		_, _, err := parseOpenAICPSCustomIdentity(s)
		return err
	}
	if s.UserAgent != "" || (s.Client != "desktop" && s.Client != "cli") || (s.Platform != "macos" && s.Platform != "linux" && s.Platform != "windows") || (s.VersionMode != "latest" && s.VersionMode != "fixed") {
		return invalid
	}
	if s.CLIEntry != "" && (s.Client != "cli" || (s.CLIEntry != "tui" && s.CLIEntry != "exec")) {
		return invalid
	}
	for _, value := range []string{s.Originator, s.OSType, s.OSVersion, s.Arch, s.Terminal} {
		if value != "" && (!openAICPSSafeHeader(value, 128) || strings.ContainsAny(value, "();\\")) {
			return invalid
		}
	}
	if s.Client == "cli" && (s.DesktopVersion != "" || s.DesktopBuild != "") {
		return invalid
	}
	if s.VersionMode == "latest" {
		if s.CodexVersion != "" || s.DesktopVersion != "" || s.DesktopBuild != "" || (s.VersionLag != nil && (*s.VersionLag < 1 || *s.VersionLag > 10)) {
			return invalid
		}
		return nil
	}
	if s.VersionLag != nil || !openAICPSCoreVersionValid(s.CodexVersion) {
		return invalid
	}
	if s.Client == "desktop" && (len(s.DesktopVersion) > 64 || !openAICPSNumericVersionPattern.MatchString(s.DesktopVersion) || len(s.DesktopBuild) > 32 || !openAICPSBuildPattern.MatchString(s.DesktopBuild)) {
		return invalid
	}
	return nil
}
