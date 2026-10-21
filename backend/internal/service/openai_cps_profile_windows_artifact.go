package service

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func (r *OpenAICPSProfileResolver) readWindowsArtifact(remote *openAICPSRemoteArtifact, arch string) (OpenAICPSRelease, error) {
	archive, err := zip.NewReader(remote, remote.size)
	if err != nil || len(archive.File) > 20000 {
		return OpenAICPSRelease{}, fmt.Errorf("invalid CPS Desktop MSIX")
	}
	files := make(map[string]*zip.File)
	for _, file := range archive.File {
		if _, exists := files[file.Name]; exists {
			return OpenAICPSRelease{}, fmt.Errorf("duplicate CPS Desktop MSIX entry")
		}
		files[file.Name] = file
	}
	if err := validateOpenAICPSWindowsManifest(files["AppxManifest.xml"], arch); err != nil {
		return OpenAICPSRelease{}, err
	}
	if files["app/resources/app.asar"] == nil || files["app/resources/codex.exe"] == nil {
		return OpenAICPSRelease{}, fmt.Errorf("CPS Desktop MSIX missing package or Core")
	}
	asar, err := files["app/resources/app.asar"].Open()
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	defer asar.Close()
	release, err := readOpenAICPSASARPackage(asar, files["app/resources/app.asar"].UncompressedSize64)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	coreFile := files["app/resources/codex.exe"]
	if coreFile.CompressedSize64 > 256*1024*1024 || coreFile.UncompressedSize64 > 512*1024*1024 {
		return OpenAICPSRelease{}, fmt.Errorf("CPS Desktop MSIX Core exceeds scan bounds")
	}
	core, err := coreFile.Open()
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	defer core.Close()
	release.CodexVersion, err = scanOpenAICPSCore(core, "windows", arch)
	release.VerifiedAt = r.now()
	return release, err
}

func validateOpenAICPSWindowsManifest(file *zip.File, arch string) error {
	if file == nil || file.UncompressedSize64 > 128*1024 {
		return fmt.Errorf("invalid CPS Desktop MSIX manifest")
	}
	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	decoder := xml.NewDecoder(io.LimitReader(reader, 128*1024+1))
	for {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("CPS Desktop MSIX identity not found")
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Identity" {
			continue
		}
		name, platformArch := "", ""
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "Name":
				name = attr.Value
			case "ProcessorArchitecture":
				platformArch = attr.Value
			}
		}
		wantArch := "x64"
		if arch == "arm64" {
			wantArch = arch
		}
		if name != "OpenAI.Codex" || platformArch != wantArch {
			return fmt.Errorf("CPS Desktop MSIX platform mismatch")
		}
		return nil
	}
}

func readOpenAICPSASARPackage(reader io.Reader, size uint64) (OpenAICPSRelease, error) {
	position, length, consumed, err := readOpenAICPSASARLocation(reader, size)
	if err != nil {
		return OpenAICPSRelease{}, err
	}
	if _, err := io.CopyN(io.Discard, reader, int64(position-consumed)); err != nil {
		return OpenAICPSRelease{}, err
	}
	return readOpenAICPSDesktopPackage(reader, length)
}

func readOpenAICPSASARLocation(reader io.Reader, size uint64) (position, length, consumed uint64, err error) {
	prefix := make([]byte, 16)
	if _, err := io.ReadFull(reader, prefix); err != nil {
		return 0, 0, 0, err
	}
	headerSize := uint64(binary.LittleEndian.Uint32(prefix[4:8]))
	jsonSize := uint64(binary.LittleEndian.Uint32(prefix[12:16]))
	if binary.LittleEndian.Uint32(prefix[:4]) != 4 || headerSize < 8 || headerSize > 16*1024*1024 || jsonSize > headerSize-8 || headerSize+8 > size {
		return 0, 0, 0, fmt.Errorf("invalid CPS ASAR header")
	}
	header := make([]byte, jsonSize)
	if _, err := io.ReadFull(reader, header); err != nil {
		return 0, 0, 0, err
	}
	var metadata struct {
		Files map[string]struct {
			Offset   string `json:"offset"`
			Size     uint64 `json:"size"`
			Unpacked any    `json:"unpacked"`
			Link     any    `json:"link"`
		} `json:"files"`
	}
	if json.Unmarshal(header, &metadata) != nil {
		return 0, 0, 0, fmt.Errorf("invalid CPS ASAR index")
	}
	location, ok := metadata.Files["package.json"]
	offset, err := strconv.ParseUint(location.Offset, 10, 64)
	if !ok || err != nil || location.Unpacked != nil || location.Link != nil || offset > 128*1024*1024 || location.Size == 0 || location.Size > 256*1024 {
		return 0, 0, 0, fmt.Errorf("invalid CPS ASAR package location")
	}
	position, consumed = offset+headerSize+8, jsonSize+16
	if position < consumed || position > 128*1024*1024 || position+location.Size > size || position+location.Size < position {
		return 0, 0, 0, fmt.Errorf("CPS ASAR package outside artifact")
	}
	return position, location.Size, consumed, nil
}

func readOpenAICPSDesktopPackage(reader io.Reader, length uint64) (OpenAICPSRelease, error) {
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		return OpenAICPSRelease{}, err
	}
	var pkg struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Build   string `json:"codexBuildNumber"`
		Flavor  string `json:"codexBuildFlavor"`
	}
	if json.Unmarshal(body, &pkg) != nil || pkg.Name != "openai-codex-electron" || pkg.Flavor != "prod" || !openAICPSCoreVersionValid(pkg.Version) || !openAICPSBuildPattern.MatchString(pkg.Build) || strings.Trim(pkg.Build, "0") == "" {
		return OpenAICPSRelease{}, fmt.Errorf("invalid CPS Desktop package metadata")
	}
	return OpenAICPSRelease{DesktopVersion: pkg.Version, DesktopBuild: pkg.Build}, nil
}
