package phpjson

import (
	"bytes"
	"encoding/json"
)

// PHP writes an empty object as [].
func Object(data []byte) (map[string]any, error) {
	object := map[string]any{}
	if compact := bytes.Join(bytes.Fields(data), nil); bytes.Equal(compact, []byte("[]")) {
		return object, nil
	}
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}

	return object, nil
}
