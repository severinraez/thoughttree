package store

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // the formats image.DecodeConfig can read
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"os"
	"slices"
	"strings"
)

// MaxImageSize is how many bytes an image may have.
const MaxImageSize = 5 << 20

var (
	// ErrImageType is returned for data that is not an image of a known type.
	ErrImageType = errors.New("not a PNG, JPEG, GIF or WebP image")
	// ErrImageSize is returned for an image of more than MaxImageSize bytes.
	ErrImageSize = fmt.Errorf("image larger than %d MB", MaxImageSize>>20)
)

// Image is an image of an idea.
type Image struct {
	Type string // media type, for example "image/png"
	Data []byte
}

// imageTypes are the media types by file extension. The extensions are the
// names that package image has for the formats.
var imageTypes = map[string]string{
	"png":  "image/png",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
}

// ImageTypes returns the media types an image may have, sorted.
func ImageTypes() []string { return slices.Sorted(maps.Values(imageTypes)) }

// CheckImage returns an error wrapping ErrImageType or ErrImageSize if
// AddImage would refuse data.
func CheckImage(data []byte) error {
	_, err := imageExt(data)
	return err
}

// imageExt returns the file extension for an image, going by its content.
func imageExt(data []byte) (string, error) {
	if len(data) > MaxImageSize {
		return "", ErrImageSize
	}
	return imageFormat(data)
}

// imageFormat is imageExt for an image of any size.
func imageFormat(data []byte) (string, error) {
	// The standard library cannot read WebP, so only the start of the file is
	// checked: "RIFF", a size, "WEBP" and the name of the first chunk.
	if len(data) > 16 && string(data[:4]) == "RIFF" && string(data[8:15]) == "WEBPVP8" {
		return "webp", nil
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || imageTypes[format] == "" {
		return "", ErrImageType
	}
	return format, nil
}

// AddImage stores an image of the idea and returns its name, which is random
// and ends in the extension for the image's type.
func (s *Store) AddImage(ideaID string, data []byte) (name string, err error) {
	ext, err := imageExt(data)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return "", err
	}
	id, err := s.unusedID(func(id string) string { return s.imageFile(ideaID, id+"."+ext) })
	if err != nil {
		return "", err
	}
	name = id + "." + ext
	return name, writeFile(s.imageFile(ideaID, name), data)
}

// Image returns the image of the idea that AddImage stored under name.
func (s *Store) Image(ideaID, name string) (Image, error) {
	if !validID(ideaID) {
		return Image{}, invalidID("idea", ideaID)
	}
	// Only names of the form AddImage makes get through, so none leads out of
	// the images folder.
	id, ext, _ := strings.Cut(name, ".")
	if !validID(id) || imageTypes[ext] == "" {
		return Image{}, invalidID("image", name)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.imageFile(ideaID, name))
	if err != nil {
		return Image{}, notFound("image", name, err)
	}
	return Image{Type: imageTypes[ext], Data: data}, nil
}
