package provider

import "strings"

// SplitImage sépare le dépôt et le tag d'une image. Le tag explicite
// l'emporte sur celui de l'image ; par défaut latest. Le ":" d'un port de
// registry (gitlab.local:5050/...) n'est pas un tag.
func SplitImage(image, tag string) (string, string) {
	repo := image
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		repo = image[:i]
		if tag == "" {
			tag = image[i+1:]
		}
	}
	return repo, OrLatest(tag)
}

// ImageRef : l'image complète (dépôt:tag), tag vide : latest ; l'inverse de
// SplitImage
func ImageRef(repo, tag string) string { return repo + ":" + OrLatest(tag) }

// LatestTag : le tag d'une image qui n'en précise pas
const LatestTag = "latest"

// OrLatest : tag, ou latest s'il est vide
func OrLatest(tag string) string {
	if tag == "" {
		return LatestTag
	}
	return tag
}

// MutableTag : le tag (vide : latest) peut désigner une autre image demain ;
// il ne désigne pas une version, ni pour une promotion ni pour un retour
func MutableTag(tag string) bool { return tag == "" || tag == LatestTag }
