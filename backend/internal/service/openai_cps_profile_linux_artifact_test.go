package service

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/ulikunitz/xz"
)

func cpsProfileXZ(t *testing.T, body []byte, blockSize int64) []byte {
	var compressed bytes.Buffer
	writer, err := (xz.WriterConfig{DictCap: 1 << 20, BlockSize: blockSize}).NewWriter(&compressed)
	require.NoError(t, err)
	_, err = writer.Write(body)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return compressed.Bytes()
}

func cpsProfileDEB(t *testing.T, arch string, breakCore bool) []byte {
	var data bytes.Buffer
	archive := tar.NewWriter(&data)
	core := cpsProfileCore("linux", arch, "0.157.0-alpha.2")
	if breakCore {
		core[18] ^= 1
	}
	for _, entry := range []struct {
		path string
		body []byte
	}{
		{"usr/share/ignored.bin", bytes.Repeat([]byte{'z'}, 100000)},
		{"./usr/lib/chatgpt/resources/app.asar", cpsProfileASAR(t)},
		{"./usr/lib/chatgpt/resources/codex", core},
	} {
		require.NoError(t, archive.WriteHeader(&tar.Header{Name: entry.path, Size: int64(len(entry.body)), Mode: 0644}))
		_, err := archive.Write(entry.body)
		require.NoError(t, err)
	}
	require.NoError(t, archive.Close())
	deb := []byte("!<arch>\n")
	for _, entry := range []struct {
		name string
		body []byte
	}{{"debian-binary", []byte("2.0\n")}, {"data.tar.xz", cpsProfileXZ(t, data.Bytes(), 32768)}} {
		deb = append(deb, []byte(fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n", entry.name, 0, 0, 0, "100644", len(entry.body)))...)
		deb = append(deb, entry.body...)
		if len(entry.body)%2 != 0 {
			deb = append(deb, '\n')
		}
	}
	return deb
}

func TestOpenAICPSProfileLinuxArtifactTupleAndArchitecture(t *testing.T) {
	for _, arch := range []string{"x86_64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			artifact := cpsProfileDEB(t, arch, false)
			r := NewOpenAICPSProfileResolver(cpsProfileArtifactClient(t, artifact, "", false))
			s := cpsProfileSelection("desktop", "linux", "latest")
			s.Arch = arch
			require.NoError(t, r.Refresh(context.Background(), s))
			p, err := r.ResolveSelection(context.Background(), s)
			require.NoError(t, err)
			require.Equal(t, "0.157.0-alpha.2", p.CodexVersion)
			require.Equal(t, "26.1001.12345", p.DesktopVersion)
			require.Equal(t, "9800", p.DesktopBuild)
			r.client = cpsProfileArtifactClient(t, cpsProfileDEB(t, arch, true), "", false)
			require.Error(t, r.Refresh(context.Background(), s))
			p, err = r.ResolveSelection(context.Background(), s)
			require.NoError(t, err)
			require.Equal(t, "0.157.0-alpha.2", p.CodexVersion)
		})
	}
}

func TestOpenAICPSProfileLinuxArtifactRejectsCorruption(t *testing.T) {
	artifact := cpsProfileDEB(t, "x86_64", false)
	for _, variant := range [][]byte{artifact[:len(artifact)-20], []byte("broken"), append([]byte(nil), artifact...)} {
		if len(variant) == len(artifact) {
			start, length, err := locateOpenAICPSDEBData(bytes.NewReader(variant), int64(len(variant)))
			require.NoError(t, err)
			variant[start+length-1] ^= 1
		}
		r := NewOpenAICPSProfileResolver(cpsProfileArtifactClient(t, variant, "", false))
		require.Error(t, r.Refresh(context.Background(), cpsProfileSelection("desktop", "linux", "latest")))
	}
}

func TestOpenAICPSProfileIndexedXZSkipsUnusedCorruptBlocks(t *testing.T) {
	body := bytes.Repeat([]byte("abcdef"), 20000)
	compressed := cpsProfileXZ(t, body, 32768)
	indexed, err := newOpenAICPSIndexedXZ(bytes.NewReader(compressed), 0, int64(len(compressed)))
	require.NoError(t, err)
	compressed[indexed.blocks[0].offset+20] ^= 1
	var actual [40]byte
	_, err = indexed.ReadAt(actual[:], 80000)
	require.NoError(t, err)
	require.Equal(t, body[80000:80040], actual[:])
	_, err = indexed.ReadAt(actual[:], 98300)
	require.NoError(t, err)
	require.Equal(t, body[98300:98340], actual[:])
	_, err = indexed.ReadAt(actual[:], 0)
	require.Error(t, err)
	_, err = indexed.ReadAt(actual[:], indexed.size)
	require.ErrorIs(t, err, io.EOF)
}

func TestOpenAICPSProfileIndexedXZRejectsEnvelopeAndLimits(t *testing.T) {
	compressed := cpsProfileXZ(t, bytes.Repeat([]byte{1}, 10000), 32768)
	for _, at := range []int{8, len(compressed) - 1, len(compressed) - 16, 30} {
		broken := append([]byte(nil), compressed...)
		broken[at] ^= 1
		reader, err := newOpenAICPSIndexedXZ(bytes.NewReader(broken), 0, int64(len(broken)))
		if err == nil {
			_, err = reader.ReadAt(make([]byte, 10), 0)
		}
		require.Error(t, err)
	}
	cursor := 0
	_, err := openAICPSXZVLI([]byte{0x80, 0}, &cursor)
	require.Error(t, err)
	block := []byte{2, 0, 0x21, 1, 40, 0, 0, 0, 0, 0, 0, 0}
	require.Error(t, validateOpenAICPSXZFilter(block))
}

func TestOpenAICPSProfileIndexedXZRejectsOversizedIndexRecords(t *testing.T) {
	compressed := cpsProfileXZ(t, bytes.Repeat([]byte{1}, 10000), 32768)
	footer := compressed[len(compressed)-12:]
	indexSize := (int(binary.LittleEndian.Uint32(footer[4:8])) + 1) * 4
	start := len(compressed) - 12 - indexSize
	for _, fields := range [][]uint64{{1, 100, openAICPSXZMaxBlock + 1}, {1, openAICPSXZMaxBlock + 1, 10}, {4097}} {
		index := []byte{0}
		for _, value := range fields {
			index = openAICPSXZPutVLI(index, value)
		}
		for len(index)%4 != 0 {
			index = append(index, 0)
		}
		index = binary.LittleEndian.AppendUint32(index, crc32.ChecksumIEEE(index))
		newFooter := binary.LittleEndian.AppendUint32(nil, uint32(len(index)/4-1))
		newFooter = append(newFooter, compressed[6:8]...)
		newFooter = append(binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(newFooter)), newFooter...)
		newFooter = append(newFooter, 'Y', 'Z')
		malformed := append(append(append([]byte(nil), compressed[:start]...), index...), newFooter...)
		_, err := newOpenAICPSIndexedXZ(bytes.NewReader(malformed), 0, int64(len(malformed)))
		require.Error(t, err)
	}
}

func TestOpenAICPSProfileCoreMarkerParsesAdjacentRustStrings(t *testing.T) {
	core := cpsProfileCore("linux", "arm64", "0.157.0-alpha.2")
	copy(core[4100:], []byte("codex-mcp-client/0.157.0-alpha.2response"))
	version, err := scanOpenAICPSCore(bytes.NewReader(core), "linux", "arm64")
	require.NoError(t, err)
	require.Equal(t, "0.157.0-alpha.2", version)
}

func TestOpenAICPSProfileLinuxRejectsChangedETagAndEncodedRanges(t *testing.T) {
	artifact := cpsProfileDEB(t, "arm64", false)
	for _, failure := range []string{"etag", "encoding", "weak"} {
		t.Run(failure, func(t *testing.T) {
			base := cpsProfileArtifactClient(t, artifact, "", false).Transport
			client := &http.Client{Transport: cpsProfileTransport(func(request *http.Request) (*http.Response, error) {
				require.Equal(t, "identity", request.Header.Get("Accept-Encoding"))
				require.Contains(t, request.URL.String(), "linux/deb/latest/chatgpt_arm64.deb")
				response, err := base.RoundTrip(request)
				if request.Method == http.MethodGet && failure == "etag" {
					response.Header.Set("ETag", `"different"`)
				}
				if request.Method == http.MethodGet && failure == "encoding" {
					response.Header.Set("Content-Encoding", "gzip")
				}
				if failure == "weak" {
					response.Header.Set("ETag", `W/"same-artifact"`)
				}
				return response, err
			})}
			r := NewOpenAICPSProfileResolver(client)
			s := cpsProfileSelection("desktop", "linux", "latest")
			s.Arch = "arm64"
			require.Error(t, r.Refresh(context.Background(), s))
			p, err := r.ResolveSelection(context.Background(), s)
			require.NoError(t, err)
			require.Equal(t, "0.155.0-alpha.9", p.CodexVersion)
		})
	}
}

func TestOpenAICPSProfileLinuxPAXMetadataAndHeaderBounds(t *testing.T) {
	pending := map[string]string{}
	value := "path=usr/lib/chatgpt/resources/app.asar\n"
	length := len(value) + 3
	for {
		actual := len(fmt.Sprintf("%d %s", length, value))
		if actual == length {
			break
		}
		length = actual
	}
	require.NoError(t, applyOpenAICPSTarExtension(pending, 'x', []byte(fmt.Sprintf("%d %s", length, value))))
	require.Equal(t, "usr/lib/chatgpt/resources/app.asar", pending["path"])
	require.Error(t, applyOpenAICPSTarExtension(pending, 'x', []byte("999 path=x\n")))
	require.NoError(t, applyOpenAICPSTarExtension(pending, 'L', []byte("usr/lib/chatgpt/resources/codex\x00")))
	require.True(t, strings.HasSuffix(pending["path"], "/codex"))
	_, _, err := parseOpenAICPSTarHeader(make([]byte, 512))
	require.Error(t, err)
}
