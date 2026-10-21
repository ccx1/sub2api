package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func cpsProfileZIP(t *testing.T, entries map[string][]byte) []byte {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, body := range entries {
		file, err := archive.Create(name)
		require.NoError(t, err)
		_, err = file.Write(body)
		require.NoError(t, err)
	}
	require.NoError(t, archive.Close())
	return buffer.Bytes()
}

func cpsProfileCore(platform, arch, version string) []byte {
	core := make([]byte, 8192)
	if platform == "macos" {
		copy(core, []byte{0xcf, 0xfa, 0xed, 0xfe})
		binary.LittleEndian.PutUint32(core[4:8], 0x0100000c)
	} else if platform == "linux" {
		copy(core, []byte{0x7f, 'E', 'L', 'F', 2, 1})
		machine := uint16(62)
		if arch == "arm64" {
			machine = 183
		}
		binary.LittleEndian.PutUint16(core[18:20], machine)
	} else {
		copy(core, []byte("MZ"))
		binary.LittleEndian.PutUint32(core[60:64], 128)
		copy(core[128:], []byte{'P', 'E', 0, 0})
		machine := uint16(0x8664)
		if arch == "arm64" {
			machine = 0xaa64
		}
		binary.LittleEndian.PutUint16(core[132:134], machine)
	}
	copy(core[4100:], []byte("codex-mcp-client/"+version+"\x00"))
	return core
}

func cpsProfileArtifactClient(t *testing.T, artifact []byte, appcast string, badRange bool) *http.Client {
	return &http.Client{Transport: cpsProfileTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() == openAICPSAppcastURL {
			return &http.Response{StatusCode: 200, ContentLength: int64(len(appcast)), Body: io.NopCloser(strings.NewReader(appcast))}, nil
		}
		header := make(http.Header)
		header.Set("ETag", `"same-artifact"`)
		if request.Method == http.MethodHead {
			return &http.Response{StatusCode: 200, ContentLength: int64(len(artifact)), Header: header, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		var start, end int64
		_, err := fmt.Sscanf(request.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		require.NoError(t, err)
		require.Equal(t, `"same-artifact"`, request.Header.Get("If-Match"))
		header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(artifact)))
		if badRange {
			header.Set("Content-Range", "bytes 0-1/2")
		}
		return &http.Response{StatusCode: 206, ContentLength: end - start + 1, Header: header, Body: io.NopCloser(bytes.NewReader(artifact[start : end+1]))}, nil
	})}
}

func TestOpenAICPSProfileMacArtifactTupleAndExactRange(t *testing.T) {
	artifact := cpsProfileZIP(t, map[string][]byte{"Codex.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex": cpsProfileCore("macos", "arm64", "0.157.4")})
	appcast := fmt.Sprintf(`<rss xmlns:sparkle="http://sparkle-project.org/xml-namespaces/sparkle"><channel><item><sparkle:shortVersionString>26.1001.12345</sparkle:shortVersionString><sparkle:version>9000</sparkle:version><enclosure url="https://persistent.oaistatic.com/codex-app-prod/Codex.zip" length="%d" sparkle:edSignature="present" /></item></channel></rss>`, len(artifact))
	r := NewOpenAICPSProfileResolver(cpsProfileArtifactClient(t, artifact, appcast, false))
	s := defaultOpenAICPSProfileSelection()
	require.NoError(t, r.Refresh(context.Background(), s))
	p, err := r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.157.4", p.CodexVersion)
	require.Equal(t, "26.1001.12345", p.DesktopVersion)
	require.Equal(t, "9000", p.DesktopBuild)
	r = NewOpenAICPSProfileResolver(cpsProfileArtifactClient(t, artifact, appcast, true))
	require.Error(t, r.Refresh(context.Background(), s))
	p, err = r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.153.4", p.CodexVersion)
	r = NewOpenAICPSProfileResolver(cpsProfileArtifactClient(t, artifact, strings.Replace(appcast, "persistent.oaistatic.com/codex-app-prod/Codex.zip", "example.invalid/Codex.zip", 1), false))
	require.Error(t, r.Refresh(context.Background(), s))
}

func cpsProfileASAR(t *testing.T) []byte {
	pkg := []byte(`{"name":"openai-codex-electron","version":"26.1001.12345","codexBuildNumber":"9800","codexBuildFlavor":"prod"}`)
	header, err := json.Marshal(map[string]any{"files": map[string]any{"package.json": map[string]any{"offset": "0", "size": len(pkg)}}})
	require.NoError(t, err)
	headerSize := len(header) + 8
	prefix := make([]byte, 16)
	binary.LittleEndian.PutUint32(prefix[0:4], 4)
	binary.LittleEndian.PutUint32(prefix[4:8], uint32(headerSize))
	binary.LittleEndian.PutUint32(prefix[12:16], uint32(len(header)))
	return append(append(prefix, header...), pkg...)
}

func TestOpenAICPSProfileWindowsSameArtifactAndArchitecture(t *testing.T) {
	entries := map[string][]byte{"AppxManifest.xml": []byte(`<Package><Identity Name="OpenAI.Codex" ProcessorArchitecture="x64" /></Package>`), "app/resources/app.asar": cpsProfileASAR(t), "app/resources/codex.exe": cpsProfileCore("windows", "x86_64", "0.157.0-alpha.2")}
	artifact := cpsProfileZIP(t, entries)
	r := NewOpenAICPSProfileResolver(cpsProfileArtifactClient(t, artifact, "", false))
	s := cpsProfileSelection("desktop", "windows", "latest")
	require.NoError(t, r.Refresh(context.Background(), s))
	p, err := r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.157.0-alpha.2", p.CodexVersion)
	require.Equal(t, "26.1001.12345", p.DesktopVersion)
	require.Equal(t, "9800", p.DesktopBuild)
	s.Arch = "arm64"
	require.Error(t, r.Refresh(context.Background(), s))
	p, err = r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.154.0-alpha.6.2", p.CodexVersion)
}

func TestOpenAICPSProfileBundledCoreScannerBoundary(t *testing.T) {
	core := cpsProfileCore("macos", "arm64", "0.157.4")
	core = append(core, make([]byte, 100000)...)
	clear(core[4100:4200])
	copy(core[64*1024-8:], []byte("codex-mcp-client/0.157.4\x00"))
	version, err := scanOpenAICPSCore(bytes.NewReader(core), "macos", "arm64")
	require.NoError(t, err)
	require.Equal(t, "0.157.4", version)
	_, err = scanOpenAICPSCore(bytes.NewReader(core), "windows", "x86_64")
	require.Error(t, err)
}
