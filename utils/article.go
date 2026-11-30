// Package utils provides helper utilities.
package utils

import (
	"fmt"
	"strings"
)

// ArticleToMarkdown converts a Twitter Article (Draft.js content state) to Markdown
func ArticleToMarkdown(articleData map[string]interface{}) string {
	if articleData == nil {
		return ""
	}

	result, ok := articleData["result"].(map[string]interface{})
	if !ok {
		return ""
	}

	// New shape: content_state directly under result.
	// Legacy shape: result.content.content_state.
	var contentState map[string]interface{}
	if cs, ok := result["content_state"].(map[string]interface{}); ok {
		contentState = cs
	} else if content, ok := result["content"].(map[string]interface{}); ok {
		if cs, ok := content["content_state"].(map[string]interface{}); ok {
			contentState = cs
		}
	}

	// Fallback to plain_text when no content_state is available.
	if contentState == nil {
		if pt, ok := result["plain_text"].(string); ok {
			return pt
		}
		return ""
	}

	blocks, ok := contentState["blocks"].([]interface{})
	if !ok {
		return ""
	}

	entityMap := normalizeEntityMap(contentState["entityMap"])
	mediaURLs := buildMediaURLs(result["media_entities"])

	var lines []string
	for _, block := range blocks {
		blockMap, ok := block.(map[string]interface{})
		if !ok {
			continue
		}

		blockType, _ := blockMap["type"].(string)
		text, _ := blockMap["text"].(string)

		// Handle entity ranges for inline links
		if entityRanges, ok := blockMap["entityRanges"].([]interface{}); ok && len(entityRanges) > 0 {
			text = applyEntityRanges(text, entityRanges, entityMap)
		}

		// Handle inline styles
		if inlineStyleRanges, ok := blockMap["inlineStyleRanges"].([]interface{}); ok && len(inlineStyleRanges) > 0 {
			text = applyInlineStyles(text, inlineStyleRanges)
		}

		switch blockType {
		case "header-one":
			lines = append(lines, "# "+text)
		case "header-two":
			lines = append(lines, "## "+text)
		case "header-three":
			lines = append(lines, "### "+text)
		case "blockquote":
			lines = append(lines, "> "+text)
		case "unordered-list-item":
			lines = append(lines, "- "+text)
		case "ordered-list-item":
			// Find the index in the blocks for numbering
			// For simplicity, we just use 1. here; proper numbering would require tracking
			lines = append(lines, "1. "+text)
		case "code-block":
			lines = append(lines, "```", text, "```")
		case "atomic":
			// Handle atomic blocks (images, videos, etc.)
			atomicContent := handleAtomicBlock(blockMap, entityMap, mediaURLs)
			if atomicContent != "" {
				lines = append(lines, atomicContent)
			}
		case "unstyled":
			if text != "" {
				lines = append(lines, text)
			}
		default:
			if text != "" {
				lines = append(lines, text)
			}
		}
	}

	return strings.Join(lines, "\n\n")
}

// ExtractArticleMetadata extracts metadata from article data and returns it as a map.
func ExtractArticleMetadata(articleData map[string]interface{}) map[string]interface{} {
	if articleData == nil {
		return nil
	}

	metadata := make(map[string]interface{})

	// Look for data nested under "result", or directly in articleData
	source := articleData
	if result, ok := articleData["result"].(map[string]interface{}); ok {
		source = result
	}

	// Extract title
	if title, ok := source["title"].(string); ok {
		metadata["title"] = title
	}

	// Extract lifecycle state
	if state, ok := source["lifecycle_state"].(string); ok {
		metadata["lifecycle_state"] = state
	}

	// Extract cover image URL from cover_media.media_info.original_img_url
	if cover, ok := source["cover_media"].(map[string]interface{}); ok {
		if mediaInfo, ok := cover["media_info"].(map[string]interface{}); ok {
			if url, ok := mediaInfo["original_img_url"].(string); ok {
				metadata["cover_image_url"] = url
			}
		}
	}

	return metadata
}

// ArticleMetadata holds article metadata
type ArticleMetadata struct {
	Title         string
	State         string
	CoverImageURL string
}

// normalizeEntityMap normalizes the entity map for easier lookup.
// Handles both map-shape and array-of-{key,value}-shape entity maps.
func normalizeEntityMap(entityMap interface{}) map[string]map[string]interface{} {
	result := make(map[string]map[string]interface{})

	if entityMap == nil {
		return result
	}

	switch em := entityMap.(type) {
	case map[string]interface{}:
		for key, value := range em {
			if vm, ok := value.(map[string]interface{}); ok {
				result[key] = vm
			}
		}
	case map[interface{}]interface{}:
		for key, value := range em {
			if keyStr, ok := key.(string); ok {
				if vm, ok := value.(map[string]interface{}); ok {
					result[keyStr] = vm
				}
			}
		}
	case []interface{}:
		for _, item := range em {
			itemMap, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			var keyStr string
			switch k := itemMap["key"].(type) {
			case float64:
				keyStr = fmt.Sprintf("%d", int(k))
			case string:
				keyStr = k
			default:
				continue
			}
			if vm, ok := itemMap["value"].(map[string]interface{}); ok {
				result[keyStr] = vm
			}
		}
	}

	return result
}

// buildMediaURLs extracts a media_id -> URL mapping from the media_entities
// array on the article result. For each media item it prefers
// media_info.original_img_url and falls back to the first
// video_info.variants[].url.
func buildMediaURLs(mediaEntities interface{}) map[string]string {
	urls := make(map[string]string)
	arr, ok := mediaEntities.([]interface{})
	if !ok {
		return urls
	}
	for _, item := range arr {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		var mediaID string
		switch id := m["media_id"].(type) {
		case string:
			mediaID = id
		case float64:
			mediaID = fmt.Sprintf("%d", int(id))
		default:
			continue
		}
		if mediaID == "" {
			continue
		}
		if mi, ok := m["media_info"].(map[string]interface{}); ok {
			if u, ok := mi["original_img_url"].(string); ok && u != "" {
				urls[mediaID] = u
				continue
			}
		}
		if vi, ok := m["video_info"].(map[string]interface{}); ok {
			if variants, ok := vi["variants"].([]interface{}); ok {
				for _, v := range variants {
					vm, ok := v.(map[string]interface{})
					if !ok {
						continue
					}
					if u, ok := vm["url"].(string); ok && u != "" {
						urls[mediaID] = u
						break
					}
				}
			}
		}
	}
	return urls
}

// applyEntityRanges applies entity ranges (links, mentions) to text
func applyEntityRanges(text string, ranges []interface{}, entityMap map[string]map[string]interface{}) string {
	if len(ranges) == 0 {
		return text
	}

	var result strings.Builder
	lastOffset := 0

	for _, r := range ranges {
		rangeMap, ok := r.(map[string]interface{})
		if !ok {
			continue
		}

		offset := 0
		length := 0
		entityKey := ""

		if o, ok := rangeMap["offset"].(float64); ok {
			offset = int(o)
		}
		if l, ok := rangeMap["length"].(float64); ok {
			length = int(l)
		}
		if ek, ok := rangeMap["key"].(float64); ok {
			entityKey = fmt.Sprintf("%d", int(ek))
		} else if ekStr, ok := rangeMap["key"].(string); ok {
			entityKey = ekStr
		}

		// Add text before entity
		if offset > lastOffset {
			result.WriteString(text[lastOffset:offset])
		}

		// Get entity text
		endOffset := offset + length
		if endOffset > len(text) {
			endOffset = len(text)
		}
		entityText := text[offset:endOffset]

		// Apply entity transformation
		if entity, ok := entityMap[entityKey]; ok {
			entityType, _ := entity["type"].(string)
			entityData, _ := entity["data"].(map[string]interface{})

			switch entityType {
			case "LINK":
				if url, ok := entityData["url"].(string); ok {
					result.WriteString(fmt.Sprintf("[%s](%s)", entityText, url))
				} else {
					result.WriteString(entityText)
				}
			case "MENTION":
				if handle, ok := entityData["handle"].(string); ok {
					result.WriteString(fmt.Sprintf("[@%s](https://x.com/%s)", handle, handle))
				} else {
					result.WriteString(entityText)
				}
			default:
				result.WriteString(entityText)
			}
		} else {
			result.WriteString(entityText)
		}

		lastOffset = endOffset
	}

	// Add remaining text
	if lastOffset < len(text) {
		result.WriteString(text[lastOffset:])
	}

	return result.String()
}

// applyInlineStyles applies inline styles (bold, italic, code) to text.
// Style names are compared case-insensitively so that API values like "Bold"
// and "Italic" are handled alongside the uppercase Draft.js forms.
func applyInlineStyles(text string, ranges []interface{}) string {
	if len(ranges) == 0 {
		return text
	}

	// Sort ranges by offset
	var sortedRanges []struct {
		offset int
		length int
		style  string
	}

	for _, r := range ranges {
		rangeMap, ok := r.(map[string]interface{})
		if !ok {
			continue
		}

		offset := 0
		length := 0
		style := ""

		if o, ok := rangeMap["offset"].(float64); ok {
			offset = int(o)
		}
		if l, ok := rangeMap["length"].(float64); ok {
			length = int(l)
		}
		if s, ok := rangeMap["style"].(string); ok {
			style = s
		}

		sortedRanges = append(sortedRanges, struct {
			offset int
			length int
			style  string
		}{offset, length, style})
	}

	// Simple approach: process styles one at a time
	// For a complete solution, we would need to handle overlapping styles
	result := text
	offset := 0

	for _, r := range sortedRanges {
		if r.offset+r.length > len(result) {
			continue
		}

		before := result[:r.offset+offset]
		textPart := result[r.offset+offset : r.offset+offset+r.length]
		after := result[r.offset+offset+r.length:]

		var wrapped string
		switch strings.ToUpper(r.style) {
		case "BOLD":
			wrapped = "**" + textPart + "**"
		case "ITALIC":
			wrapped = "*" + textPart + "*"
		case "CODE":
			wrapped = "`" + textPart + "`"
		default:
			wrapped = textPart
		}

		result = before + wrapped + after
		offset += len(wrapped) - len(textPart)
	}

	return result
}

// handleAtomicBlock handles atomic blocks (images, videos, embeds, media).
// mediaURLs resolves MEDIA entity mediaIds to downloadable URLs.
func handleAtomicBlock(block map[string]interface{}, entityMap map[string]map[string]interface{}, mediaURLs map[string]string) string {
	// Check if this block references an entity
	if entityRanges, ok := block["entityRanges"].([]interface{}); ok && len(entityRanges) > 0 {
		for _, r := range entityRanges {
			rangeMap, ok := r.(map[string]interface{})
			if !ok {
				continue
			}

			var entityKey string
			if ek, ok := rangeMap["key"].(float64); ok {
				entityKey = fmt.Sprintf("%d", int(ek))
			} else if ekStr, ok := rangeMap["key"].(string); ok {
				entityKey = ekStr
			}

			if entityData, ok := entityMap[entityKey]; ok {
				entityType, _ := entityData["type"].(string)
				data, _ := entityData["data"].(map[string]interface{})

				switch entityType {
				case "IMAGE":
					if src, ok := data["src"].(string); ok {
						return fmt.Sprintf("![%s](%s)", data["alt"], src)
					}
				case "EMBED":
					if src, ok := data["src"].(string); ok {
						return fmt.Sprintf("[%s](%s)", "Embedded content", src)
					}
				case "MEDIA":
					if url := resolveMediaURL(data, mediaURLs); url != "" {
						return fmt.Sprintf("![](%s)", url)
					}
				}
			}
		}
	}
	return ""
}

// resolveMediaURL resolves a MEDIA entity's data to a URL via the mediaURLs
// lookup. Looks at data.mediaItems[].mediaId.
func resolveMediaURL(data map[string]interface{}, mediaURLs map[string]string) string {
	items, ok := data["mediaItems"].([]interface{})
	if !ok {
		return ""
	}
	for _, item := range items {
		im, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		var mediaID string
		switch id := im["mediaId"].(type) {
		case string:
			mediaID = id
		case float64:
			mediaID = fmt.Sprintf("%d", int(id))
		}
		if mediaID == "" {
			continue
		}
		if url, ok := mediaURLs[mediaID]; ok {
			return url
		}
	}
	return ""
}
