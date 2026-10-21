package service

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"sort"

	"github.com/ulikunitz/xz"
)

const openAICPSXZMaxBlock = 64 * 1024 * 1024

type openAICPSXZBlock struct {
	compressed, unpacked, offset, position int64
}

// 使用索引定位 tar 内容，只下载并校验实际访问的压缩块。
type openAICPSIndexedXZ struct {
	source io.ReaderAt
	header []byte
	blocks []openAICPSXZBlock
	size   int64
	cached int
	buffer []byte
}

func newOpenAICPSIndexedXZ(source io.ReaderAt, start, length int64) (*openAICPSIndexedXZ, error) {
	if start < 0 || length < 32 || start > 4294967295-length {
		return nil, fmt.Errorf("invalid CPS XZ bounds")
	}
	header, footer := make([]byte, 12), make([]byte, 12)
	if _, err := source.ReadAt(header, start); err != nil {
		return nil, err
	}
	if _, err := source.ReadAt(footer, start+length-12); err != nil {
		return nil, err
	}
	if !bytes.Equal(header[:6], []byte{0xfd, '7', 'z', 'X', 'Z', 0}) || crc32.ChecksumIEEE(header[6:8]) != binary.LittleEndian.Uint32(header[8:]) || !bytes.Equal(footer[10:], []byte("YZ")) || !bytes.Equal(footer[8:10], header[6:8]) || crc32.ChecksumIEEE(footer[4:10]) != binary.LittleEndian.Uint32(footer[:4]) {
		return nil, fmt.Errorf("invalid CPS XZ stream identity")
	}
	indexSize := (int64(binary.LittleEndian.Uint32(footer[4:8])) + 1) * 4
	if indexSize < 8 || indexSize > 1024*1024 || indexSize > length-24 {
		return nil, fmt.Errorf("CPS XZ index exceeded bounds")
	}
	index := make([]byte, indexSize)
	if _, err := source.ReadAt(index, start+length-12-indexSize); err != nil {
		return nil, err
	}
	if index[0] != 0 || crc32.ChecksumIEEE(index[:len(index)-4]) != binary.LittleEndian.Uint32(index[len(index)-4:]) {
		return nil, fmt.Errorf("invalid CPS XZ index checksum")
	}
	reader := &openAICPSIndexedXZ{source: source, header: header, cached: -1}
	if err := reader.parseIndex(index[:len(index)-4], start, start+length-12-indexSize); err != nil {
		return nil, err
	}
	return reader, nil
}

func (r *openAICPSIndexedXZ) parseIndex(index []byte, start, end int64) error {
	cursor := 1
	count, err := openAICPSXZVLI(index, &cursor)
	if err != nil || count == 0 || count > 4096 {
		return fmt.Errorf("invalid CPS XZ block count")
	}
	offset := start + 12
	for range count {
		compressed, err1 := openAICPSXZVLI(index, &cursor)
		unpacked, err2 := openAICPSXZVLI(index, &cursor)
		if err1 != nil || err2 != nil || compressed == 0 || compressed > openAICPSXZMaxBlock || unpacked == 0 || unpacked > openAICPSXZMaxBlock {
			return fmt.Errorf("CPS XZ block exceeded bounds")
		}
		r.blocks = append(r.blocks, openAICPSXZBlock{int64(compressed), int64(unpacked), offset, r.size})
		offset += (int64(compressed) + 3) &^ 3
		r.size += int64(unpacked)
		if offset > end || r.size > 4*1024*1024*1024 {
			return fmt.Errorf("CPS XZ stream exceeded bounds")
		}
	}
	if offset != end || !bytes.Equal(index[cursor:], make([]byte, len(index)-cursor)) {
		return fmt.Errorf("invalid CPS XZ index padding or offsets")
	}
	return nil
}

func (r *openAICPSIndexedXZ) ReadAt(p []byte, offset int64) (int, error) {
	if offset < 0 || offset > r.size {
		return 0, io.EOF
	}
	n := 0
	for len(p) > 0 && offset < r.size {
		i := sort.Search(len(r.blocks), func(i int) bool { return r.blocks[i].position > offset }) - 1
		if i < 0 {
			return n, fmt.Errorf("invalid CPS XZ block offset")
		}
		if r.cached != i {
			if err := r.decodeBlock(i); err != nil {
				return n, err
			}
		}
		count := copy(p, r.buffer[offset-r.blocks[i].position:])
		n, offset, p = n+count, offset+int64(count), p[count:]
	}
	if len(p) > 0 {
		return n, io.EOF
	}
	return n, nil
}

func (r *openAICPSIndexedXZ) decodeBlock(i int) error {
	block := r.blocks[i]
	padded := (block.compressed + 3) &^ 3
	compressed := make([]byte, padded)
	if _, err := r.source.ReadAt(compressed, block.offset); err != nil {
		return err
	}
	if err := validateOpenAICPSXZFilter(compressed); err != nil {
		return err
	}
	index, footer := openAICPSXZSingleBlockEnvelope(block, r.header)
	reader, err := (xz.ReaderConfig{DictCap: 1 << 20, SingleStream: true}).NewReader(io.MultiReader(bytes.NewReader(r.header), bytes.NewReader(compressed), bytes.NewReader(index), bytes.NewReader(footer)))
	if err != nil {
		return err
	}
	buffer := r.buffer
	if int64(cap(buffer)) < block.unpacked+1 {
		buffer = make([]byte, block.unpacked+1)
	} else {
		buffer = buffer[:block.unpacked+1]
	}
	r.buffer, r.cached = nil, -1
	n, err := io.ReadFull(reader, buffer)
	if err != io.ErrUnexpectedEOF || int64(n) != block.unpacked {
		return fmt.Errorf("invalid CPS XZ block checksum or decompressed length: %v", err)
	}
	r.buffer, r.cached = buffer[:n], i
	return nil
}

func validateOpenAICPSXZFilter(block []byte) error {
	if len(block) < 8 {
		return fmt.Errorf("invalid CPS XZ block header")
	}
	headerLength := (int(block[0]) + 1) * 4
	if headerLength < 8 || headerLength > len(block) || block[1]&0x3f != 0 {
		return fmt.Errorf("unsupported CPS XZ filter chain")
	}
	cursor := 2
	for _, mask := range []byte{0x40, 0x80} {
		if block[1]&mask != 0 {
			if _, err := openAICPSXZVLI(block[:headerLength-4], &cursor); err != nil {
				return err
			}
		}
	}
	id, err1 := openAICPSXZVLI(block[:headerLength-4], &cursor)
	length, err2 := openAICPSXZVLI(block[:headerLength-4], &cursor)
	if err1 != nil || err2 != nil || id != 0x21 || length != 1 || cursor >= headerLength-4 || block[cursor] > 28 {
		return fmt.Errorf("CPS XZ dictionary or filter exceeded bounds")
	}
	return nil
}

func openAICPSXZSingleBlockEnvelope(block openAICPSXZBlock, header []byte) ([]byte, []byte) {
	index := []byte{0, 1}
	index = openAICPSXZPutVLI(index, uint64(block.compressed))
	index = openAICPSXZPutVLI(index, uint64(block.unpacked))
	for len(index)%4 != 0 {
		index = append(index, 0)
	}
	index = binary.LittleEndian.AppendUint32(index, crc32.ChecksumIEEE(index))
	footer := binary.LittleEndian.AppendUint32(nil, uint32(len(index)/4-1))
	footer = append(footer, header[6:8]...)
	footer = append(binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(footer)), footer...)
	return index, append(footer, 'Y', 'Z')
}

func openAICPSXZVLI(body []byte, cursor *int) (uint64, error) {
	var value uint64
	for shift := 0; shift < 63 && *cursor < len(body); shift += 7 {
		b := body[*cursor]
		*cursor = *cursor + 1
		value |= uint64(b&127) << shift
		if b&128 == 0 {
			if shift > 0 && b == 0 {
				break
			}
			return value, nil
		}
	}
	return 0, fmt.Errorf("invalid CPS XZ variable integer")
}

func openAICPSXZPutVLI(body []byte, value uint64) []byte {
	for value >= 128 {
		body = append(body, byte(value&127)|128)
		value >>= 7
	}
	return append(body, byte(value))
}
