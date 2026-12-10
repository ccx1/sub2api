package service

import (
	"fmt"
	"mime"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

func ParseOpenAIVideoRequest(contentType string, body []byte) (GrokMediaRequestInfo, error) {
	info := GrokMediaRequestInfo{N: 1}
	mediaType, _, err := mime.ParseMediaType(contentType)
	isMultipart := err == nil && mediaType == "multipart/form-data"
	fields := make(map[string]string)
	capture := func(name, value string, isFile bool) error {
		canonical := openAIVideoFieldName(name, "model", "seconds", "duration", "n", "size", "resolution", "resolution_name",
			"prompt", "image", "images", "reference_images", "image_url", "mask", "mask_image_url", "input_reference", "first_frame", "last_frame", "metadata")
		if prefix, _, indexed := strings.Cut(name, "["); isMultipart && indexed && strings.EqualFold(prefix, "image") {
			if prefix != "image" || !isFile {
				return fmt.Errorf("invalid video image field name")
			}
			return nil
		}
		if canonical == "" {
			return nil
		}
		// Multipart image parts accumulate in the moderation input. JSON keys and
		// scalar multipart fields must be unique: upstream decoders may pick a
		// different occurrence than the moderation parser.
		repeatable := isMultipart && (canonical == "image" || canonical == "image_url" ||
			(isFile && (canonical == "images" || canonical == "input_reference" || canonical == "first_frame" || canonical == "last_frame")))
		seenName := canonical
		if canonical == "mask_image_url" {
			seenName = "mask"
		}
		if _, duplicate := fields[seenName]; canonical != name || (duplicate && !repeatable) {
			return fmt.Errorf("invalid or repeated video field %q", canonical)
		}
		fields[seenName] = strings.TrimSpace(value)
		if isFile {
			switch canonical {
			case "image", "images", "mask", "input_reference", "first_frame", "last_frame":
				return nil
			default:
				return fmt.Errorf("video field %q must be a text part", canonical)
			}
		}
		if isMultipart {
			switch canonical {
			case "input_reference", "metadata":
				nested := gjson.Parse(value)
				if !gjson.Valid(value) || !nested.IsObject() {
					return fmt.Errorf("video field %q must be a JSON object", canonical)
				}
				return parseOpenAIVideoNestedImages(canonical, nested, &info)
			case "images", "reference_images", "first_frame", "last_frame":
				return fmt.Errorf("video field %q requires an image upload", canonical)
			}
		}
		return nil
	}

	switch {
	case contentType == "" || mediaType == "application/json":
		request := gjson.ParseBytes(body)
		if !gjson.ValidBytes(body) || !request.IsObject() || request.Get("model").Type != gjson.String {
			return info, fmt.Errorf("video request must be a JSON object with a string model")
		}
		request.ForEach(func(key, value gjson.Result) bool {
			err = capture(key.String(), value.String(), false)
			return err == nil
		})
		if err != nil {
			return info, err
		}
		parseGrokMediaJSONRequest(body, &info)
		for _, name := range []string{"image", "images", "reference_images", "mask"} {
			value := request.Get(name)
			images := []gjson.Result{value}
			if name != "mask" && value.IsArray() {
				images = value.Array()
			}
			for _, image := range images {
				if err := validateOpenAIVideoImageJSON(image); err != nil {
					return info, err
				}
			}
		}
		for _, name := range []string{"input_reference", "metadata"} {
			if err := parseOpenAIVideoNestedImages(name, request.Get(name), &info); err != nil {
				return info, err
			}
		}
	case err == nil && mediaType == "multipart/form-data":
		if err := parseOpenAIVideoMultipartRequest(contentType, body, &info, capture); err != nil {
			return info, err
		}
	default:
		return info, fmt.Errorf("video request requires JSON or multipart/form-data")
	}
	if info.Model == "" {
		return info, fmt.Errorf("model is required")
	}
	if n, present := fields["n"]; present && n != "1" {
		return info, fmt.Errorf("only one video per request is supported")
	}
	if seconds, duration := fields["seconds"], fields["duration"]; seconds != "" && duration != "" && seconds != duration {
		return info, fmt.Errorf("seconds and duration must agree")
	}
	// Video usage stores seconds as an integer. Keep the relay's duration intact
	// rather than applying the xAI-specific 15 second limit.
	duration := fields["seconds"]
	if duration == "" {
		duration = fields["duration"]
	}
	seconds, err := strconv.ParseInt(duration, 10, 32)
	if err != nil || seconds <= 0 {
		return info, fmt.Errorf("seconds must be a positive integer")
	}
	info.DurationSeconds = int(seconds)
	info.Resolution = openAIVideoResolution(fields["resolution"], fields["resolution_name"], info.Size)
	if strings.Contains(strings.ToLower(info.Model), "seedance") {
		info.Resolution, err = seedanceVideoResolution(info.Model, fields["resolution"], fields["resolution_name"], info.Size)
		if err != nil {
			return info, err
		}
	}
	return info, nil
}

func openAIVideoFieldName(name string, fields ...string) string {
	for _, field := range fields {
		if strings.EqualFold(name, field) {
			return field
		}
	}
	return ""
}

// Check only keys used by moderation, leaving unrelated relay metadata intact.
func validateOpenAIVideoJSONFields(object gjson.Result, fields ...string) error {
	if !object.IsObject() {
		return nil
	}
	seen := make(map[string]bool)
	var err error
	object.ForEach(func(key, _ gjson.Result) bool {
		name := key.String()
		if canonical := openAIVideoFieldName(name, fields...); canonical != "" {
			if canonical != name || seen[canonical] {
				err = fmt.Errorf("invalid or repeated video field %q", canonical)
				return false
			}
			seen[canonical] = true
		}
		return true
	})
	return err
}

func validateOpenAIVideoImageJSON(value gjson.Result) error {
	if err := validateOpenAIVideoJSONFields(value, "url", "image_url"); err != nil {
		return err
	}
	return validateOpenAIVideoJSONFields(value.Get("image_url"), "url")
}

func parseOpenAIVideoNestedImages(name string, value gjson.Result, info *GrokMediaRequestInfo) error {
	images := []gjson.Result{}
	switch name {
	case "input_reference":
		if err := validateOpenAIVideoJSONFields(value, "image_url"); err != nil {
			return err
		}
		images = append(images, value.Get("image_url"))
	case "metadata":
		if err := validateOpenAIVideoJSONFields(value, "content"); err != nil {
			return err
		}
		for _, item := range value.Get("content").Array() {
			if err := validateOpenAIVideoJSONFields(item, "image_url"); err != nil {
				return err
			}
			images = append(images, item.Get("image_url"))
		}
	}
	for _, image := range images {
		if err := validateOpenAIVideoImageJSON(image); err != nil {
			return err
		}
		if imageURL := extractGrokMediaImageURL(image); imageURL != "" {
			info.InputImageURLs = append(info.InputImageURLs, imageURL)
		}
	}
	return nil
}

func openAIVideoResolution(values ...string) string {
	tier := VideoBillingResolution480P
	for _, value := range values {
		if candidate, ok := LookupVideoBillingResolution(value); ok {
			switch candidate {
			case VideoBillingResolution1080P:
				return candidate
			case VideoBillingResolution720P:
				tier = candidate
			}
			continue
		}
		width, height, ok := strings.Cut(strings.ToLower(strings.TrimSpace(value)), "x")
		if !ok {
			continue
		}
		w, widthErr := strconv.Atoi(width)
		h, heightErr := strconv.Atoi(height)
		if widthErr != nil || heightErr != nil {
			continue
		}
		switch {
		case min(w, h) >= 1080:
			return VideoBillingResolution1080P
		case min(w, h) >= 720:
			tier = VideoBillingResolution720P
		}
	}
	return tier
}
