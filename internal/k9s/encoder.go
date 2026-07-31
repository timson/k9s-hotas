package k9s

import (
	"fmt"
	"regexp"
	"strings"
)

var resourceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.:/-]+$`)

type Encoder struct {
	resources []string
	index     int
}

func NewEncoder(resources []string) (*Encoder, error) {
	if len(resources) == 0 {
		return nil, fmt.Errorf("resource ring cannot be empty")
	}
	for _, resource := range resources {
		if !resourceNamePattern.MatchString(resource) {
			return nil, fmt.Errorf("unsafe resource or alias %q", resource)
		}
	}
	return &Encoder{resources: append([]string(nil), resources...), index: -1}, nil
}

func (e *Encoder) Encode(action string) ([]byte, error) {
	switch action {
	case "nav.up":
		return []byte("\x1b[A"), nil
	case "nav.down":
		return []byte("\x1b[B"), nil
	case "nav.right":
		return []byte("\x1b[C"), nil
	case "nav.left":
		return []byte("\x1b[D"), nil
	case "page.up":
		return []byte("\x1b[5~"), nil
	case "page.down":
		return []byte("\x1b[6~"), nil
	case "item.open":
		return []byte("\r"), nil
	case "item.mark":
		return []byte(" "), nil
	case "view.back":
		return []byte("\x1b"), nil
	case "resource.restart":
		return []byte{0x19}, nil // Ctrl-Y
	case "resource.scale":
		return []byte{0x16}, nil // Ctrl-V
	case "resource.delete":
		return []byte{0x02}, nil // Ctrl-B
	case "resource.next":
		e.index = (e.index + 1) % len(e.resources)
		return resourceCommand(e.resources[e.index])
	case "resource.previous":
		if e.index < 0 {
			e.index = 0
		}
		e.index = (e.index - 1 + len(e.resources)) % len(e.resources)
		return resourceCommand(e.resources[e.index])
	}
	if strings.HasPrefix(action, "view.") {
		resource := strings.TrimPrefix(action, "view.")
		if !resourceNamePattern.MatchString(resource) {
			return nil, fmt.Errorf("unsafe resource or alias %q", resource)
		}
		for index, candidate := range e.resources {
			if candidate == resource {
				e.index = index
				break
			}
		}
		return resourceCommand(resource)
	}
	return nil, fmt.Errorf("cannot encode action %q", action)
}

func resourceCommand(resource string) ([]byte, error) {
	if !resourceNamePattern.MatchString(resource) {
		return nil, fmt.Errorf("unsafe resource or alias %q", resource)
	}
	return []byte(":" + resource + "\r"), nil
}
