package utils

import (
	"encoding/json"
	"log"
)

func LogShortLinkEvent(level, event string, fields map[string]any) {
	payload := make(map[string]any, len(fields)+3)
	for key, value := range fields {
		payload[key] = value
	}
	payload["level"] = level
	payload["component"] = "short_link_redirect"
	payload["event"] = event
	encoded, err := json.Marshal(payload)
	if err != nil {
		log.Printf("level=error component=short_link_redirect event=short_link_log_encoding_failed source_event=%q error=%v", event, err)
		return
	}
	log.Print(string(encoded))
}
