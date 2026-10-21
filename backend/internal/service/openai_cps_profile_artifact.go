package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

type openAICPSRemoteArtifact struct {
	resolver      *OpenAICPSProfileResolver
	ctx           context.Context
	url, etag     string
	size, fetched int64
	cache         map[int64][]byte
}

func (r *OpenAICPSProfileResolver) fetchDesktopRelease(ctx context.Context, s OpenAICPSProfileSelection) (OpenAICPSRelease, error) {
	if s.Platform == "macos" && s.architecture() == "arm64" {
		return r.fetchMacDesktopRelease(ctx)
	}
	if s.Platform == "windows" && (s.architecture() == "arm64" || s.architecture() == "x86_64") {
		name := "ChatGPT-x64.msix"
		if s.architecture() == "arm64" {
			name = "ChatGPT-arm64.msix"
		}
		remote, err := r.openArtifact(ctx, "https://persistent.oaistatic.com/codex-app-prod/"+name, 0)
		if err != nil {
			return OpenAICPSRelease{}, err
		}
		return r.readWindowsArtifact(remote, s.architecture())
	}
	if s.Platform == "linux" && (s.architecture() == "arm64" || s.architecture() == "x86_64") {
		name := "chatgpt_amd64.deb"
		if s.architecture() == "arm64" {
			name = "chatgpt_arm64.deb"
		}
		remote, err := r.openArtifact(ctx, "https://persistent.oaistatic.com/codex-app-prod/linux/deb/latest/"+name, 0)
		if err != nil {
			return OpenAICPSRelease{}, err
		}
		return r.readLinuxArtifact(remote, s.architecture())
	}
	return OpenAICPSRelease{}, fmt.Errorf("CPS Desktop automatic artifact extraction unavailable for %s/%s; retaining last verified tuple", s.Platform, s.architecture())
}

func (r *OpenAICPSProfileResolver) fetchMacDesktopRelease(ctx context.Context) (OpenAICPSRelease, error) {
	body, err := r.fetchBounded(ctx, openAICPSAppcastURL, 1024*1024)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	var feed struct {
		Channel struct {
			Items []struct {
				Version   string `xml:"shortVersionString"`
				Build     string `xml:"version"`
				Enclosure struct {
					URL       string `xml:"url,attr"`
					Length    int64  `xml:"length,attr"`
					Version   string `xml:"shortVersionString,attr"`
					Build     string `xml:"version,attr"`
					Signature string `xml:"edSignature,attr"`
				} `xml:"enclosure"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if xml.Unmarshal(body, &feed) != nil {
		return OpenAICPSRelease{}, fmt.Errorf("invalid CPS Desktop appcast")
	}
	for _, item := range feed.Channel.Items {
		version, build := item.Version, item.Build
		if version == "" {
			version = item.Enclosure.Version
		}
		if build == "" {
			build = item.Enclosure.Build
		}
		if version == "" || build == "" {
			continue
		}
		if len(version) > 64 || len(build) > 32 || !openAICPSNumericVersionPattern.MatchString(version) || !openAICPSBuildPattern.MatchString(build) || item.Enclosure.Signature == "" || item.Enclosure.Length <= 0 || item.Enclosure.Length > 4294967295 {
			return OpenAICPSRelease{}, fmt.Errorf("invalid CPS Desktop appcast identity")
		}
		parsed, parseErr := url.Parse(item.Enclosure.URL)
		if parseErr != nil || parsed.Scheme != "https" || parsed.Host != "persistent.oaistatic.com" || !strings.HasSuffix(strings.ToLower(parsed.Path), ".zip") || parsed.User != nil || parsed.Fragment != "" {
			return OpenAICPSRelease{}, fmt.Errorf("unapproved CPS Desktop artifact")
		}
		remote, err := r.openArtifact(ctx, item.Enclosure.URL, item.Enclosure.Length)
		if err != nil {
			return OpenAICPSRelease{}, err
		}
		core, err := readOpenAICPSMacCore(remote)
		if err != nil {
			return OpenAICPSRelease{}, err
		}
		return OpenAICPSRelease{CodexVersion: core, DesktopVersion: version, DesktopBuild: build, VerifiedAt: r.now()}, nil
	}
	return OpenAICPSRelease{}, fmt.Errorf("CPS Desktop appcast has no complete release")
}

func (r *OpenAICPSProfileResolver) openArtifact(ctx context.Context, target string, expected int64) (*openAICPSRemoteArtifact, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept-Encoding", "identity")
	response, err := r.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.ContentLength <= 0 || response.ContentLength > 4294967295 || (expected != 0 && response.ContentLength != expected) || !openAICPSArtifactETagValid(response.Header.Get("ETag")) || !openAICPSArtifactEncodingValid(response) {
		return nil, fmt.Errorf("invalid CPS artifact identity")
	}
	return &openAICPSRemoteArtifact{resolver: r, ctx: ctx, url: target, size: response.ContentLength, etag: response.Header.Get("ETag"), cache: make(map[int64][]byte)}, nil
}

func openAICPSArtifactETagValid(etag string) bool {
	return len(etag) >= 2 && len(etag) <= 256 && etag[0] == '"' && etag[len(etag)-1] == '"' && !strings.ContainsAny(etag, "\r\n")
}

func openAICPSArtifactEncodingValid(response *http.Response) bool {
	value := response.Header.Get("Content-Encoding")
	return !response.Uncompressed && (value == "" || value == "identity")
}

func (a *openAICPSRemoteArtifact) ReadAt(p []byte, offset int64) (int, error) {
	if offset < 0 || offset >= a.size {
		return 0, io.EOF
	}
	count := 0
	for len(p) > 0 && offset < a.size {
		start := offset / (4 * 1024 * 1024) * (4 * 1024 * 1024)
		block, err := a.block(start)
		if err != nil {
			return count, err
		}
		n := copy(p, block[offset-start:])
		count += n
		offset += int64(n)
		p = p[n:]
	}
	if len(p) > 0 {
		return count, io.EOF
	}
	return count, nil
}

func (a *openAICPSRemoteArtifact) block(start int64) ([]byte, error) {
	if block, ok := a.cache[start]; ok {
		return block, nil
	}
	length := min(int64(4*1024*1024), a.size-start)
	if a.fetched+length > 256*1024*1024 {
		return nil, fmt.Errorf("CPS artifact scan exceeded compressed byte limit")
	}
	request, _ := http.NewRequestWithContext(a.ctx, http.MethodGet, a.url, nil)
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+length-1))
	request.Header.Set("If-Match", a.etag)
	request.Header.Set("Accept-Encoding", "identity")
	response, err := a.resolver.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	wantRange := fmt.Sprintf("bytes %d-%d/%d", start, start+length-1, a.size)
	if response.StatusCode != 206 || response.ContentLength != length || response.Header.Get("Content-Range") != wantRange || response.Header.Get("ETag") != a.etag || !openAICPSArtifactEncodingValid(response) {
		return nil, fmt.Errorf("CPS artifact exact range or identity mismatch")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, length+1))
	if err != nil || int64(len(body)) != length {
		return nil, fmt.Errorf("CPS artifact range truncated")
	}
	a.fetched += length
	if len(a.cache) >= 4 {
		clear(a.cache)
	}
	a.cache[start] = body
	return body, nil
}

func readOpenAICPSMacCore(remote *openAICPSRemoteArtifact) (string, error) {
	archive, err := zip.NewReader(remote, remote.size)
	if err != nil || len(archive.File) > 20000 {
		return "", fmt.Errorf("invalid CPS Desktop ZIP")
	}
	var core *zip.File
	for _, file := range archive.File {
		if !strings.HasSuffix(file.Name, "/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex") {
			continue
		}
		if core != nil {
			return "", fmt.Errorf("multiple CPS Desktop bundled Cores")
		}
		core = file
	}
	if core == nil || core.CompressedSize64 > 256*1024*1024 || core.UncompressedSize64 > 512*1024*1024 {
		return "", fmt.Errorf("missing or oversized CPS Desktop bundled Core")
	}
	reader, err := core.Open()
	if err != nil {
		return "", err
	}
	defer reader.Close()
	return scanOpenAICPSCore(reader, "macos", "arm64")
}

func scanOpenAICPSCore(reader io.Reader, platform, arch string) (string, error) {
	header := make([]byte, 4096)
	if _, err := io.ReadFull(reader, header); err != nil {
		return "", fmt.Errorf("invalid CPS bundled Core header")
	}
	valid := false
	switch platform {
	case "linux":
		machine := uint16(62)
		if arch == "arm64" {
			machine = 183
		}
		valid = bytes.Equal(header[:6], []byte{0x7f, 'E', 'L', 'F', 2, 1}) && binary.LittleEndian.Uint16(header[18:20]) == machine
	case "macos":
		valid = bytes.Equal(header[:4], []byte{0xcf, 0xfa, 0xed, 0xfe}) && binary.LittleEndian.Uint32(header[4:8]) == 0x0100000c
	case "windows":
		offset := uint64(binary.LittleEndian.Uint32(header[60:64]))
		machine := uint16(0x8664)
		if arch == "arm64" {
			machine = 0xaa64
		}
		valid = bytes.Equal(header[:2], []byte("MZ")) && offset+6 <= uint64(len(header)) && bytes.Equal(header[offset:offset+4], []byte{'P', 'E', 0, 0}) && binary.LittleEndian.Uint16(header[offset+4:offset+6]) == machine
	}
	if !valid {
		return "", fmt.Errorf("CPS bundled Core platform mismatch")
	}
	stream := io.MultiReader(bytes.NewReader(header), io.LimitReader(reader, 512*1024*1024-int64(len(header))))
	buffer, carry := make([]byte, 64*1024), []byte(nil)
	for {
		n, err := stream.Read(buffer)
		window := append(carry, buffer[:n]...)
		if version := scanOpenAICPSCoreMarker(window, err == io.EOF); version != "" {
			return version, nil
		}
		carry = append([]byte(nil), window[max(0, len(window)-96):]...)
		if err != nil {
			return "", fmt.Errorf("CPS bundled Core version unavailable")
		}
	}
}

var openAICPSBundledVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(?:alpha|beta|rc)(?:\.(?:0|[1-9][0-9]*))+)?`)

func scanOpenAICPSCoreMarker(window []byte, allowEnd bool) string {
	anchor := []byte("codex-mcp-client/")
	for len(window) > 0 {
		index := bytes.Index(window, anchor)
		if index < 0 {
			return ""
		}
		window = window[index+len(anchor):]
		match := openAICPSBundledVersion.Find(window)
		if len(match) == 0 || len(match) > 64 || (len(match) == len(window) && !allowEnd) {
			continue
		}
		if len(match) < len(window) && (strings.ContainsRune("0123456789.+-", rune(window[len(match)]))) {
			continue
		}
		return string(match)
	}
	return ""
}
