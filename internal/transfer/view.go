package transfer

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"
)

func pictureFormat(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	case ".gif":
		return "gif"
	}
	return ""
}

// Ordinary attachments skip decoding. For a picture, check dimensions before
// allocating pixels and reuse the single decoded frame when rendering.
func decodePicture(name string, data []byte) (image.Image, error) {
	want := pictureFormat(name)
	if want == "" {
		return nil, nil
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || format != want {
		return nil, errors.New("Image rejected. Cannot decode the expected format. Check the file and extension.")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 8000000 {
		return nil, errors.New("Image rejected. Maximum 8192 per side and 8 million pixels.")
	}
	img, actual, e := image.Decode(bytes.NewReader(data))
	if e != nil || actual != want {
		return nil, errors.New("Image rejected. The picture is incomplete or invalid.")
	}
	return img, nil
}

func preview(name string, data []byte, plain bool) string {
	img, err := decodePicture(name, data)
	if err != nil {
		return err.Error()
	}
	if img == nil {
		return "Not a supported image. Use /files or /export N."
	}
	return thumbnail(img, plain) + name
}

func thumbnail(img image.Image, plain bool) string {
	box := img.Bounds()
	width := min(36, box.Dx(), max(1, 20*box.Dx()/box.Dy()))
	height := min(10, max(1, width*box.Dy()/box.Dx()/2))
	var buf strings.Builder
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			r, g, b, _ := img.At(box.Min.X+x*box.Dx()/width, box.Min.Y+y*box.Dy()/height).RGBA()
			if plain {
				buf.WriteByte(" .:-=+*#%@"[int((r+g+b)*9/(65535*3))])
			} else {
				fmt.Fprintf(&buf, "\x1b[38;5;%dm█", 16+36*(r*5/65535)+6*(g*5/65535)+b*5/65535)
			}
		}
		if !plain {
			buf.WriteString("\x1b[0m")
		}
		buf.WriteByte('\n')
	}
	return buf.String()
}
