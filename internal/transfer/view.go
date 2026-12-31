package transfer

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"
)

func validImage(name string, data []byte) bool {
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 8000000 {
		return false
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext != "."+format && !(format == "jpeg" && ext == ".jpg") {
		return false
	}
	_, actual, e := image.Decode(bytes.NewReader(data))
	return e == nil && actual == format
}
func (h *Hub) View() string {
	path := h.Saved()
	if path == "" {
		return "No received file in this session."
	}
	name, data, e := readSource(path)
	if e == nil && validImage(name, data) && showImage(path) {
		return "Opened image."
	}
	return "No safe viewer available for this file. Location: " + displayPath(path)
}
