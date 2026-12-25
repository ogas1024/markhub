package thumbnail

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
)

const (
	maxICOEntries = 64
	maxICODIBDim  = 1024
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

type icoDirEntry struct {
	width    int
	height   int
	bitCount int
	offset   int64
	size     int64
	isPNG    bool
}

func isICO(raw []byte) bool {
	if len(raw) < 6 {
		return false
	}
	reserved := binary.LittleEndian.Uint16(raw[0:2])
	imgType := binary.LittleEndian.Uint16(raw[2:4])
	count := binary.LittleEndian.Uint16(raw[4:6])
	return reserved == 0 && imgType == 1 && count >= 1
}

// decodeICO extracts and decodes the highest-resolution valid raster icon from a Windows ICO container,
// supporting both PNG-embedded entries and 1/4/8/24/32-bit uncompressed BMP DIB entries with AND masks.
func decodeICO(raw []byte) (image.Image, image.Config, error) {
	if !isICO(raw) {
		return nil, image.Config{}, errors.New("invalid ico header")
	}
	count := int(binary.LittleEndian.Uint16(raw[4:6]))
	if count > maxICOEntries {
		count = maxICOEntries
	}
	dirEnd := 6 + count*16
	if len(raw) < dirEnd {
		return nil, image.Config{}, errors.New("truncated ico directory")
	}

	entries := make([]icoDirEntry, 0, count)
	for i := range count {
		base := 6 + i*16
		w := int(raw[base])
		if w == 0 {
			w = 256
		}
		h := int(raw[base+1])
		if h == 0 {
			h = 256
		}
		bitCount := int(binary.LittleEndian.Uint16(raw[base+6 : base+8]))
		size := int64(binary.LittleEndian.Uint32(raw[base+8 : base+12]))
		offset := int64(binary.LittleEndian.Uint32(raw[base+12 : base+16]))
		rawLen := int64(len(raw))
		if size <= 0 || offset < int64(dirEnd) || offset > rawLen || size > rawLen-offset {
			continue
		}
		entries = append(entries, icoDirEntry{
			width:    w,
			height:   h,
			bitCount: bitCount,
			offset:   offset,
			size:     size,
			isPNG:    bytes.HasPrefix(raw[offset:offset+size], pngSignature),
		})
	}
	if len(entries) == 0 {
		return nil, image.Config{}, errors.New("ico contains no valid entries")
	}

	// Prefer highest resolution, then PNG-embedded, then higher bit depth.
	slices.SortStableFunc(entries, func(a, b icoDirEntry) int {
		areaA := a.width * a.height
		areaB := b.width * b.height
		if areaA != areaB {
			if areaA > areaB {
				return -1
			}
			return 1
		}
		if a.isPNG != b.isPNG {
			if a.isPNG {
				return -1
			}
			return 1
		}
		if a.bitCount != b.bitCount {
			if a.bitCount > b.bitCount {
				return -1
			}
			return 1
		}
		return 0
	})

	var lastErr error
	for _, entry := range entries {
		payload := raw[entry.offset : entry.offset+entry.size]
		if entry.isPNG {
			cfg, err := png.DecodeConfig(bytes.NewReader(payload))
			if err != nil {
				lastErr = err
				continue
			}
			if err := validateDimensions(cfg.Width, cfg.Height); err != nil {
				lastErr = err
				continue
			}
			img, err := png.Decode(bytes.NewReader(payload))
			if err != nil {
				lastErr = err
				continue
			}
			return img, cfg, nil
		}

		img, cfg, err := decodeICOBMPDIB(payload, entry.height)
		if err != nil {
			lastErr = err
			continue
		}
		return img, cfg, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no decodable ico entry")
	}
	return nil, image.Config{}, fmt.Errorf("decode ico: %w", lastErr)
}

func decodeICOBMPDIB(payload []byte, dirHeight int) (image.Image, image.Config, error) {
	if len(payload) < 40 {
		return nil, image.Config{}, errors.New("truncated ico dib header")
	}
	headerSize := binary.LittleEndian.Uint32(payload[0:4])
	if headerSize < 40 || uint64(headerSize) > uint64(len(payload)) {
		return nil, image.Config{}, fmt.Errorf("unsupported ico dib header size %d", headerSize)
	}
	biWidth, widthNeg := readICODIBDim(payload[4:8])
	absH, topDown := readICODIBDim(payload[8:12])
	biBitCount := int(binary.LittleEndian.Uint16(payload[14:16]))
	biCompression := binary.LittleEndian.Uint32(payload[16:20])
	biClrUsed := int(binary.LittleEndian.Uint32(payload[32:36]))

	if widthNeg {
		return nil, image.Config{}, errors.New("negative ico dib width")
	}
	if biCompression != 0 {
		return nil, image.Config{}, fmt.Errorf("unsupported ico dib compression %d", biCompression)
	}
	switch biBitCount {
	case 1, 4, 8, 24, 32:
	default:
		return nil, image.Config{}, fmt.Errorf("unsupported ico dib bit depth %d", biBitCount)
	}

	hasMask := true
	actualH := absH / 2
	if actualH == 0 || (dirHeight > 0 && absH == dirHeight) {
		actualH = absH
		hasMask = false
	}
	actualW := biWidth
	if actualW <= 0 || actualH <= 0 || actualW > maxICODIBDim || actualH > maxICODIBDim {
		return nil, image.Config{}, fmt.Errorf("invalid ico dib dimensions %dx%d", actualW, actualH)
	}
	if err := validateDimensions(actualW, actualH); err != nil {
		return nil, image.Config{}, err
	}

	var palette []color.NRGBA
	paletteOffset := int(headerSize)
	paletteBytes := 0
	if biBitCount <= 8 {
		paletteCount := biClrUsed
		if paletteCount == 0 {
			paletteCount = 1 << biBitCount
		}
		if paletteCount < 0 || paletteCount > 256 {
			return nil, image.Config{}, fmt.Errorf("invalid ico palette size %d", paletteCount)
		}
		paletteBytes = paletteCount * 4
		if paletteOffset+paletteBytes > len(payload) {
			return nil, image.Config{}, errors.New("truncated ico palette")
		}
		palette = make([]color.NRGBA, paletteCount)
		for i := range paletteCount {
			p := paletteOffset + i*4
			palette[i] = color.NRGBA{
				R: payload[p+2],
				G: payload[p+1],
				B: payload[p],
				A: 255,
			}
		}
	} else if biClrUsed > 0 && biClrUsed <= 256 {
		paletteBytes = biClrUsed * 4
	}

	xorOffset := paletteOffset + paletteBytes
	xorStride := ((actualW*biBitCount + 31) / 32) * 4
	xorSize := xorStride * actualH
	if xorOffset < 0 || xorSize < 0 || xorOffset+xorSize > len(payload) {
		return nil, image.Config{}, errors.New("truncated ico pixel data")
	}

	andOffset := xorOffset + xorSize
	andStride := ((actualW + 31) / 32) * 4
	andAvailable := hasMask && andOffset+andStride*actualH <= len(payload)

	dst := image.NewNRGBA(image.Rect(0, 0, actualW, actualH))
	hasAnyAlpha := false

	for row := range actualH {
		dstY := actualH - 1 - row
		if topDown {
			dstY = row
		}
		rowData := payload[xorOffset+row*xorStride : xorOffset+(row+1)*xorStride]

		switch biBitCount {
		case 32:
			for x := range actualW {
				p := x * 4
				a := rowData[p+3]
				if a != 0 {
					hasAnyAlpha = true
				}
				dst.SetNRGBA(x, dstY, color.NRGBA{
					R: rowData[p+2],
					G: rowData[p+1],
					B: rowData[p],
					A: a,
				})
			}
		case 24:
			for x := range actualW {
				p := x * 3
				dst.SetNRGBA(x, dstY, color.NRGBA{
					R: rowData[p+2],
					G: rowData[p+1],
					B: rowData[p],
					A: 255,
				})
			}
		case 8:
			for x := range actualW {
				idx := int(rowData[x])
				if idx < len(palette) {
					dst.SetNRGBA(x, dstY, palette[idx])
				}
			}
		case 4:
			for x := range actualW {
				b := rowData[x/2]
				var idx int
				if x%2 == 0 {
					idx = int((b >> 4) & 0x0f)
				} else {
					idx = int(b & 0x0f)
				}
				if idx < len(palette) {
					dst.SetNRGBA(x, dstY, palette[idx])
				}
			}
		case 1:
			for x := range actualW {
				b := rowData[x/8]
				idx := int((b >> (7 - uint(x%8))) & 1)
				if idx < len(palette) {
					dst.SetNRGBA(x, dstY, palette[idx])
				}
			}
		}
	}

	if biBitCount == 32 && !hasAnyAlpha {
		// Legacy 32-bit ICO with zeroed alpha channel: fall back to AND mask or opaque.
		for row := range actualH {
			dstY := actualH - 1 - row
			if topDown {
				dstY = row
			}
			for x := range actualW {
				off := dst.PixOffset(x, dstY)
				if andAvailable && andMaskTransparent(payload, andOffset, andStride, row, x) {
					dst.Pix[off+3] = 0
				} else {
					dst.Pix[off+3] = 255
				}
			}
		}
	} else if biBitCount < 32 && andAvailable {
		for row := range actualH {
			dstY := actualH - 1 - row
			if topDown {
				dstY = row
			}
			for x := range actualW {
				if andMaskTransparent(payload, andOffset, andStride, row, x) {
					off := dst.PixOffset(x, dstY)
					dst.Pix[off+3] = 0
				}
			}
		}
	}

	cfg := image.Config{
		ColorModel: color.NRGBAModel,
		Width:      actualW,
		Height:     actualH,
	}
	return dst, cfg, nil
}

func readICODIBDim(b []byte) (int, bool) {
	u := binary.LittleEndian.Uint32(b)
	if u&0x80000000 != 0 {
		mag := ^u + 1
		if mag > maxICODIBDim*2 {
			return 0, true
		}
		return int(mag), true
	}
	if u > maxICODIBDim*2 {
		return 0, false
	}
	return int(u), false
}

func andMaskTransparent(payload []byte, andOffset, andStride, row, x int) bool {
	b := payload[andOffset+row*andStride+x/8]
	return (b>>(7-uint(x%8)))&1 == 1
}
