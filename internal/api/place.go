package api

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxPlaceLabelRunes bounds the Rex session name in a place.
const maxPlaceLabelRunes = 64

// ParsePlace reads where a move or a start puts the session on its machine:
// "" is the machine's own choice, "rex" a new Rex session, and "rex:NAME" a
// new tab in the open Rex session with that label or ID.
func ParsePlace(place string) (rex bool, name string, err error) {
	if place == "" {
		return false, "", nil
	}
	backend, name, named := strings.Cut(place, ":")
	switch {
	case backend != BackendRex:
		return false, "", errors.New("place: want rex or rex:SESSION")
	case named && name == "":
		return false, "", errors.New("place: the Rex session name is empty")
	case utf8.RuneCountInString(name) > maxPlaceLabelRunes:
		return false, "", errors.New("place: the Rex session name is longer than 64 characters")
	case !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl):
		return false, "", errors.New("place: the Rex session name has a control character")
	}
	return true, name, nil
}
