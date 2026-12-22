package acp

import "encoding/json"

// MarshalJSON keeps negotiated ACP capabilities aligned with the conformance
// manifest. A stable optional capability is not emitted until its end-to-end
// implementation is marked advertised.
func (c SessionCapabilities) MarshalJSON() ([]byte, error) {
	type wire struct {
		Meta                  Meta                             `json:"_meta,omitempty"`
		List                  *struct{}                        `json:"list,omitempty"`
		Resume                *struct{}                        `json:"resume,omitempty"`
		Delete                *struct{}                        `json:"delete,omitempty"`
		Close                 *struct{}                        `json:"close,omitempty"`
		AdditionalDirectories *struct{}                        `json:"additionalDirectories,omitempty"`
		SystemPrompt          *SessionSystemPromptCapabilities `json:"systemPrompt,omitempty"`
		Options               *SessionOptionsCapabilities      `json:"options,omitempty"`
		Title                 *SessionTitleCapabilities        `json:"title,omitempty"`
	}

	out := wire{
		Meta:   c.Meta,
		List:   c.List,
		Resume: c.Resume,
		Delete: c.Delete,
		Close:  c.Close,
	}
	if feature, ok := stableFeature("session/additional_directories"); ok && feature.Advertised {
		out.AdditionalDirectories = c.AdditionalDirectories
	}
	if feature, ok := stableFeature("session/system_prompt"); ok && feature.Advertised {
		out.SystemPrompt = c.SystemPrompt
	}
	if feature, ok := stableFeature("session/options"); ok && feature.Advertised {
		out.Options = c.Options
	}
	if feature, ok := stableFeature("session/set_title"); ok && feature.Advertised {
		out.Title = c.Title
	}
	return json.Marshal(out)
}
