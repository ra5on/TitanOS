package docker

import (
	"context"
	"strings"
)

// imageRef is the name the container's image was asked for. Docker lists
// the bare ID as soon as that name points to another image, for example
// because another app with the same image was updated; the container still
// knows the name. It never changes, so each container is asked only once.
// With an error the listed image is returned.
func (m *Manager) imageRef(ctx context.Context, c apiContainer) (string, error) {
	if !strings.HasPrefix(c.Image, "sha256:") {
		return c.Image, nil
	}
	m.imageRefMu.Lock()
	ref := m.imageRefs[c.ID]
	m.imageRefMu.Unlock()
	if ref != "" {
		return ref, nil
	}
	var info apiInspect
	if err := m.api.getJSON(ctx, "/containers/"+c.ID+"/json", nil, &info); err != nil {
		return c.Image, err
	}
	ref = info.Config.Image
	if ref == "" {
		ref = c.Image
	}
	m.imageRefMu.Lock()
	m.imageRefs[c.ID] = ref
	m.imageRefMu.Unlock()
	return ref, nil
}

// forgetImageRefs drops the names of containers that are gone.
func (m *Manager) forgetImageRefs(containers []apiContainer) {
	m.imageRefMu.Lock()
	defer m.imageRefMu.Unlock()
	if len(m.imageRefs) == 0 {
		return
	}
	kept := map[string]string{}
	for _, c := range containers {
		if ref := m.imageRefs[c.ID]; ref != "" {
			kept[c.ID] = ref
		}
	}
	m.imageRefs = kept
}

// fixedImage tells whether ref names the image id itself, by ID or by
// digest: no update can move such a name.
func fixedImage(ref, id string) bool {
	return strings.HasPrefix(ref, "sha256:") || strings.Contains(ref, "@") ||
		len(ref) >= 12 && strings.HasPrefix(strings.TrimPrefix(id, "sha256:"), ref)
}
