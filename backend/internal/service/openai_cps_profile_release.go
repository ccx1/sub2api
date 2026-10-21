package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const openAICPSCLIReleaseURL = "https://registry.npmjs.org/@openai%2Fcodex/latest"
const openAICPSAppcastURL = "https://persistent.oaistatic.com/codex-app-prod/appcast.xml"

func (r *OpenAICPSProfileResolver) fetchRelease(ctx context.Context, s OpenAICPSProfileSelection) (OpenAICPSRelease, error) {
	if s.Client == "desktop" {
		return r.fetchDesktopRelease(ctx, s)
	}
	if s.architecture() != "arm64" && s.architecture() != "x86_64" {
		return OpenAICPSRelease{}, fmt.Errorf("unsupported official CPS CLI architecture")
	}
	body, err := r.fetchBounded(ctx, openAICPSCLIReleaseURL, 256*1024)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	var release struct {
		Name         string            `json:"name"`
		Version      string            `json:"version"`
		Dependencies map[string]string `json:"optionalDependencies"`
	}
	if json.Unmarshal(body, &release) != nil || release.Name != "@openai/codex" || !openAICPSStableCLIVersion(release.Version) {
		return OpenAICPSRelease{}, fmt.Errorf("invalid official CPS CLI stable release")
	}
	for _, target := range []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64", "win32-arm64", "win32-x64"} {
		if release.Dependencies["@openai/codex-"+target] != "npm:@openai/codex@"+release.Version+"-"+target {
			return OpenAICPSRelease{}, fmt.Errorf("official CPS CLI platform dependency mismatch")
		}
	}
	return OpenAICPSRelease{CodexVersion: release.Version, VerifiedAt: r.now()}, nil
}

func openAICPSStableCLIVersion(value string) bool {
	if !openAICPSCoreVersionValid(value) || strings.ContainsAny(value, "-+") {
		return false
	}
	for _, part := range strings.Split(value, ".") {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil || number > 999 {
			return false
		}
	}
	return true
}

func (r *OpenAICPSProfileResolver) fetchBounded(ctx context.Context, target string, maximum int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	response, err := r.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("official CPS release check failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.ContentLength > maximum {
		return nil, fmt.Errorf("official CPS release response rejected")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil || int64(len(body)) > maximum {
		return nil, fmt.Errorf("official CPS release response exceeded bounds")
	}
	return body, nil
}

func openAICPSReleaseAccepts(s OpenAICPSProfileSelection, previous, next OpenAICPSRelease) error {
	if s.Client == "desktop" {
		oldBuild, oldErr := strconv.ParseUint(previous.DesktopBuild, 10, 64)
		newBuild, newErr := strconv.ParseUint(next.DesktopBuild, 10, 64)
		if oldErr != nil || newErr != nil || newBuild < oldBuild || (newBuild == oldBuild && !openAICPSReleaseSame(previous, next)) {
			return fmt.Errorf("official CPS Desktop tuple rollback or same-build conflict")
		}
		return nil
	}
	oldParts, newParts := strings.Split(previous.CodexVersion, "."), strings.Split(next.CodexVersion, ".")
	for i := 0; i < 3; i++ {
		a, _ := strconv.ParseUint(oldParts[i], 10, 64)
		b, _ := strconv.ParseUint(newParts[i], 10, 64)
		if b > a {
			return nil
		}
		if b < a {
			return fmt.Errorf("official CPS CLI version rollback")
		}
	}
	return nil
}
