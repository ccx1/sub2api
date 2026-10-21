package service

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type openAICPSTarLocation struct {
	offset, size int64
}

type openAICPSTarEntry struct {
	name         string
	size, offset int64
	kind         byte
}

func (r *OpenAICPSProfileResolver) readLinuxArtifact(remote *openAICPSRemoteArtifact, arch string) (OpenAICPSRelease, error) {
	start, length, err := locateOpenAICPSDEBData(remote, remote.size)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	indexed, err := newOpenAICPSIndexedXZ(remote, start, length)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	asar, core, err := locateOpenAICPSLinuxFiles(indexed)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	position, size, _, err := readOpenAICPSASARLocation(io.NewSectionReader(indexed, asar.offset, asar.size), uint64(asar.size))
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	release, err := readOpenAICPSDesktopPackage(io.NewSectionReader(indexed, asar.offset+int64(position), int64(size)), size)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	release.CodexVersion, err = scanOpenAICPSCore(io.NewSectionReader(indexed, core.offset, core.size), "linux", arch)
	release.VerifiedAt = r.now()
	return release, err
}

func locateOpenAICPSDEBData(reader io.ReaderAt, total int64) (int64, int64, error) {
	magic := make([]byte, 8)
	if _, err := reader.ReadAt(magic, 0); err != nil || !bytes.Equal(magic, []byte("!<arch>\n")) {
		return 0, 0, fmt.Errorf("invalid CPS Desktop DEB header")
	}
	offset := int64(8)
	var data openAICPSTarLocation
	for i := 0; i < 16 && offset+60 <= total; i++ {
		header := make([]byte, 60)
		if _, err := reader.ReadAt(header, offset); err != nil || !bytes.Equal(header[58:], []byte("`\n")) {
			return 0, 0, fmt.Errorf("invalid CPS Desktop DEB member")
		}
		length, err := strconv.ParseInt(strings.TrimSpace(string(header[48:58])), 10, 64)
		if err != nil || length <= 0 || length > total-offset-60 {
			return 0, 0, fmt.Errorf("CPS DEB member outside artifact")
		}
		if strings.TrimSuffix(strings.TrimSpace(string(header[:16])), "/") == "data.tar.xz" {
			if data.size != 0 {
				return 0, 0, fmt.Errorf("duplicate CPS Desktop DEB data member")
			}
			data = openAICPSTarLocation{offset + 60, length}
		}
		offset += 60 + length + length%2
	}
	if offset != total || data.size == 0 {
		return 0, 0, fmt.Errorf("missing CPS Desktop DEB XZ data or invalid member bounds")
	}
	return data.offset, data.size, nil
}

func locateOpenAICPSLinuxFiles(reader *openAICPSIndexedXZ) (asar, core openAICPSTarLocation, err error) {
	offset := int64(0)
	pending := make(map[string]string)
	for i := 0; i < 30000 && offset+512 <= reader.size; i++ {
		header := make([]byte, 512)
		if _, err = reader.ReadAt(header, offset); err != nil {
			return
		}
		if bytes.Equal(header, make([]byte, 512)) {
			break
		}
		var name string
		var size int64
		name, size, err = parseOpenAICPSTarHeader(header)
		if err != nil || size > reader.size-offset-512 {
			return asar, core, fmt.Errorf("invalid CPS Desktop tar entry")
		}
		var extended bool
		entry := openAICPSTarEntry{name, size, offset, header[156]}
		entry, extended, err = resolveOpenAICPSTarEntry(reader, entry, pending)
		if err != nil {
			return
		}
		name, size = entry.name, entry.size
		location := openAICPSTarLocation{offset + 512, size}
		if extended {
			offset += 512 + ((size + 511) &^ 511)
			continue
		}
		switch strings.TrimPrefix(name, "./") {
		case "usr/lib/chatgpt/resources/app.asar":
			if asar.size != 0 || (header[156] != 0 && header[156] != '0') || size < 16 {
				return asar, core, fmt.Errorf("invalid CPS Desktop tar ASAR")
			}
			asar = location
		case "usr/lib/chatgpt/resources/codex":
			if core.size != 0 || (header[156] != 0 && header[156] != '0') || size < 4096 || size > 512*1024*1024 {
				return asar, core, fmt.Errorf("invalid CPS Desktop tar Core")
			}
			core = location
		}
		if asar.size != 0 && core.size != 0 {
			return asar, core, nil
		}
		offset += 512 + ((size + 511) &^ 511)
	}
	return asar, core, fmt.Errorf("CPS Desktop tar missing ASAR or Core")
}

func resolveOpenAICPSTarEntry(reader *openAICPSIndexedXZ, entry openAICPSTarEntry, pending map[string]string) (openAICPSTarEntry, bool, error) {
	if strings.ContainsRune("xgLK", rune(entry.kind)) {
		if entry.size > 64*1024 {
			return entry, true, fmt.Errorf("CPS tar extended metadata exceeded bounds")
		}
		body := make([]byte, entry.size)
		if _, err := reader.ReadAt(body, entry.offset+512); err != nil {
			return entry, true, err
		}
		return entry, true, applyOpenAICPSTarExtension(pending, entry.kind, body)
	}
	if pending["path"] != "" {
		entry.name = pending["path"]
	}
	if pending["size"] != "" {
		var err error
		entry.size, err = strconv.ParseInt(pending["size"], 10, 64)
		if err != nil || entry.size < 0 || entry.size > reader.size-entry.offset-512 {
			return entry, false, fmt.Errorf("invalid CPS tar extended size")
		}
	}
	clear(pending)
	return entry, false, nil
}

func applyOpenAICPSTarExtension(pending map[string]string, kind byte, body []byte) error {
	if kind == 'L' {
		pending["path"] = strings.TrimRight(string(body), "\x00\n")
		return nil
	}
	if kind == 'K' {
		return nil
	}
	for len(body) > 0 {
		space := bytes.IndexByte(body, ' ')
		if space <= 0 || space > 12 {
			return fmt.Errorf("invalid CPS tar PAX record")
		}
		length, err := strconv.ParseInt(string(body[:space]), 10, 64)
		if err != nil || length <= int64(space+2) || length > int64(len(body)) || body[length-1] != '\n' {
			return fmt.Errorf("invalid CPS tar PAX length")
		}
		key, value, found := strings.Cut(string(body[space+1:length-1]), "=")
		if !found {
			return fmt.Errorf("invalid CPS tar PAX field")
		}
		if kind == 'x' && (key == "path" || key == "size") {
			pending[key] = value
		}
		body = body[length:]
	}
	return nil
}

func parseOpenAICPSTarHeader(header []byte) (string, int64, error) {
	checksum, err := strconv.ParseInt(strings.Trim(string(header[148:156]), "\x00 "), 8, 64)
	var actual int64
	for i, b := range header {
		if i >= 148 && i < 156 {
			b = ' '
		}
		actual += int64(b)
	}
	size, sizeErr := strconv.ParseInt(strings.Trim(string(header[124:136]), "\x00 "), 8, 64)
	if err != nil || sizeErr != nil || actual != checksum || size < 0 {
		return "", 0, fmt.Errorf("invalid CPS Desktop tar checksum or size")
	}
	name := strings.TrimRight(string(header[:100]), "\x00")
	if bytes.Equal(header[257:263], []byte("ustar\x00")) {
		if prefix := strings.TrimRight(string(header[345:500]), "\x00"); prefix != "" {
			name = prefix + "/" + name
		}
	}
	return name, size, nil
}
