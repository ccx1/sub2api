package service

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"strconv"
	"strings"
)

func parseOpenAIVideoMultipartRequest(contentType string, body []byte, info *GrokMediaRequestInfo, visitField func(string, string, bool) error) error {
	if info == nil {
		return fmt.Errorf("missing media request info")
	}
	mediaType, params, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if err != nil || !strings.EqualFold(mediaType, "multipart/form-data") {
		return fmt.Errorf("invalid multipart content type")
	}
	boundary := strings.TrimSpace(params["boundary"])
	if boundary == "" {
		return fmt.Errorf("multipart boundary is required")
	}
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimSpace(part.FormName())
		if err := validateOpenAIVideoMultipartFieldName(part.Header.Get("Content-Disposition"), name); err != nil {
			_ = part.Close()
			return err
		}
		if name == "" {
			_ = part.Close()
			continue
		}
		// The body is already bounded by the request body limit; truncating a part
		// here would forward a corrupt image upstream.
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return err
		}
		fileName := strings.TrimSpace(part.FileName())
		partContentType := strings.TrimSpace(part.Header.Get("Content-Type"))
		value := ""
		if fileName == "" {
			value = strings.TrimSpace(string(data))
		}
		if visitField != nil {
			if err := visitField(name, value, fileName != ""); err != nil {
				return err
			}
		}
		if fileName != "" {
			upload := OpenAIImagesUpload{
				FieldName:   name,
				FileName:    fileName,
				ContentType: partContentType,
				Data:        data,
			}
			if name == "mask" {
				info.MaskUpload = &upload
				continue
			}
			if name == "image" || strings.HasPrefix(name, "image[") ||
				(visitField != nil && (name == "input_reference" || name == "first_frame" || name == "last_frame" || name == "images")) {
				info.Uploads = append(info.Uploads, upload)
			}
			continue
		}

		switch name {
		case "model":
			info.Model = value
		case "prompt":
			info.Prompt = value
		case "size":
			info.Size = value
		case "aspect_ratio":
			info.AspectRatio = value
		case "resolution":
			assignGrokMediaResolution(value, info)
		case "duration":
			if duration, err := strconv.Atoi(value); err == nil {
				info.DurationSeconds = duration
			}
		case "n":
			if n, err := strconv.Atoi(value); err == nil {
				info.N = n
			}
		case "image", "image_url":
			if value != "" {
				info.InputImageURLs = append(info.InputImageURLs, value)
			}
		case "mask", "mask_image_url":
			info.MaskImageURL = value
		}
	}
}

func validateOpenAIVideoMultipartFieldName(disposition, name string) error {
	disposition = strings.TrimSpace(disposition)
	if disposition == "" {
		return nil
	}
	kind, params, err := mime.ParseMediaType(disposition)
	if err != nil || (strings.EqualFold(kind, "form-data") && strings.TrimSpace(params["name"]) != name) {
		return fmt.Errorf("invalid or ambiguous video multipart field name")
	}
	// Go 的兼容 MIME 解析会静默丢弃无效扩展值；字段名禁止扩展参数，但文件名仍允许。
	quoted, escaped := false, false
	for index, char := range disposition {
		if escaped {
			escaped = false
			continue
		}
		if quoted && char == '\\' {
			escaped = true
			continue
		}
		if char == '"' {
			quoted = !quoted
			continue
		}
		if char == ';' && !quoted {
			parameter, _, _ := strings.Cut(disposition[index+1:], "=")
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(parameter)), "name*") {
				return fmt.Errorf("invalid or ambiguous video multipart field name")
			}
		}
	}
	return nil
}
