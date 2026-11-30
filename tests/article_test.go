// Package tests provides unit tests for article conversion utilities.
package tests

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/benoitpetit/xsh/utils"
)

func TestArticleToMarkdown(t *testing.T) {
	tests := []struct {
		name     string
		article  map[string]interface{}
		expected []string // Substrings expected in output
	}{
		{
			name: "empty article",
			article: map[string]interface{}{
				"result": map[string]interface{}{
					"content": map[string]interface{}{
						"content_state": map[string]interface{}{
							"blocks": []interface{}{},
						},
					},
				},
			},
			expected: []string{},
		},
		{
			name: "header one",
			article: map[string]interface{}{
				"result": map[string]interface{}{
					"content": map[string]interface{}{
						"content_state": map[string]interface{}{
							"blocks": []interface{}{
								map[string]interface{}{
									"type": "header-one",
									"text": "Test Header",
								},
							},
						},
					},
				},
			},
			expected: []string{"# Test Header"},
		},
		{
			name: "unordered list",
			article: map[string]interface{}{
				"result": map[string]interface{}{
					"content": map[string]interface{}{
						"content_state": map[string]interface{}{
							"blocks": []interface{}{
								map[string]interface{}{
									"type": "unordered-list-item",
									"text": "Item 1",
								},
								map[string]interface{}{
									"type": "unordered-list-item",
									"text": "Item 2",
								},
							},
						},
					},
				},
			},
			expected: []string{"- Item 1", "- Item 2"},
		},
		{
			name: "blockquote",
			article: map[string]interface{}{
				"result": map[string]interface{}{
					"content": map[string]interface{}{
						"content_state": map[string]interface{}{
							"blocks": []interface{}{
								map[string]interface{}{
									"type": "blockquote",
									"text": "A quote",
								},
							},
						},
					},
				},
			},
			expected: []string{"> A quote"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := utils.ArticleToMarkdown(tt.article)
			for _, expected := range tt.expected {
				if !strings.Contains(result, expected) {
					t.Errorf("ArticleToMarkdown() missing expected content %q in:\n%s", expected, result)
				}
			}
		})
	}
}

// TestArticleToMarkdown_CurrentShape verifies that content_state directly under
// result (no content wrapper) renders correctly.
func TestArticleToMarkdown_CurrentShape(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type":              "header-two",
						"text":              "Current Shape Header",
						"inlineStyleRanges": []interface{}{},
						"entityRanges":      []interface{}{},
					},
					map[string]interface{}{
						"type":              "unstyled",
						"text":              "A paragraph underneath.",
						"inlineStyleRanges": []interface{}{},
						"entityRanges":      []interface{}{},
					},
				},
				"entityMap": []interface{}{},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	for _, want := range []string{"## Current Shape Header", "A paragraph underneath."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in output:\n%s", want, got)
		}
	}
}

// TestArticleToMarkdown_ArrayEntityMap verifies that an array-shaped entityMap
// produces Markdown links.
func TestArticleToMarkdown_ArrayEntityMap(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type": "unstyled",
						"text": "Click here for more",
						"entityRanges": []interface{}{
							map[string]interface{}{
								"offset": float64(6),
								"length": float64(4),
								"key":    float64(0),
							},
						},
						"inlineStyleRanges": []interface{}{},
					},
				},
				"entityMap": []interface{}{
					map[string]interface{}{
						"key": float64(0),
						"value": map[string]interface{}{
							"type": "LINK",
							"data": map[string]interface{}{
								"url": "https://example.com",
							},
						},
					},
				},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	want := "[here](https://example.com)"
	if !strings.Contains(got, want) {
		t.Errorf("want %q in output:\n%s", want, got)
	}
}

// TestArticleToMarkdown_MixedCaseStyle verifies that "Bold" (mixed case)
// produces **text** wrapping.
func TestArticleToMarkdown_MixedCaseStyle(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type": "unstyled",
						"text": "Bold and italic text",
						"inlineStyleRanges": []interface{}{
							map[string]interface{}{
								"offset": float64(0),
								"length": float64(4),
								"style":  "Bold",
							},
							map[string]interface{}{
								"offset": float64(9),
								"length": float64(6),
								"style":  "Italic",
							},
						},
						"entityRanges": []interface{}{},
					},
				},
				"entityMap": []interface{}{},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	for _, want := range []string{"**Bold**", "*italic*"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in output:\n%s", want, got)
		}
	}
}

// TestArticleToMarkdown_MediaEntity verifies that an atomic block with a MEDIA
// entity resolves through result.media_entities to produce an image.
func TestArticleToMarkdown_MediaEntity(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"media_entities": []interface{}{
				map[string]interface{}{
					"media_id": "media-1",
					"media_info": map[string]interface{}{
						"original_img_url": "https://example.com/inline.png",
					},
				},
			},
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type": "atomic",
						"text": "",
						"entityRanges": []interface{}{
							map[string]interface{}{
								"key": float64(0),
							},
						},
						"inlineStyleRanges": []interface{}{},
					},
				},
				"entityMap": []interface{}{
					map[string]interface{}{
						"key": float64(0),
						"value": map[string]interface{}{
							"type": "MEDIA",
							"data": map[string]interface{}{
								"mediaItems": []interface{}{
									map[string]interface{}{
										"mediaId": "media-1",
									},
								},
							},
						},
					},
				},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	want := "![](https://example.com/inline.png)"
	if !strings.Contains(got, want) {
		t.Errorf("want %q in output:\n%s", want, got)
	}
}

// TestArticleToMarkdown_PlainTextFallback verifies that a result with plain_text
// but no content_state returns the plain text.
func TestArticleToMarkdown_PlainTextFallback(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"plain_text": "Just some plain text\nwith a second line",
		},
	}

	got := utils.ArticleToMarkdown(article)
	if !strings.Contains(got, "Just some plain text") {
		t.Errorf("want plain text in output:\n%s", got)
	}
	if !strings.Contains(got, "with a second line") {
		t.Errorf("want second line in output:\n%s", got)
	}
}

// TestArticleToMarkdown_Fixture loads the full fixture and verifies the
// converter produces the expected Markdown fragments.
func TestArticleToMarkdown_Fixture(t *testing.T) {
	data, err := os.ReadFile("../testdata/articles/tweet_results_full.json")
	if err != nil {
		t.Fatalf("failed to read fixture: %v", err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to parse fixture: %v", err)
	}

	// Navigate to article_results
	dataMap := parsed["data"].(map[string]interface{})
	tweetResults := dataMap["tweetResult"].([]interface{})
	firstResult := tweetResults[0].(map[string]interface{})["result"].(map[string]interface{})
	article := firstResult["article"].(map[string]interface{})
	articleResults := article["article_results"].(map[string]interface{})

	got := utils.ArticleToMarkdown(articleResults)

	for _, want := range []string{
		"## Test Header",
		"**Body**",
		"[Example](https://example.com)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("fixture output missing %q in:\n%s", want, got)
		}
	}
}

// TestArticleToMarkdown_InlineStyleRangesOutOfOrder verifies that style ranges
// arriving out of order are sorted before their offsets are applied.
func TestArticleToMarkdown_InlineStyleRangesOutOfOrder(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type": "unstyled",
						"text": "Hello brave world",
						"inlineStyleRanges": []interface{}{
							map[string]interface{}{"offset": 6, "length": 5, "style": "Italic"},
							map[string]interface{}{"offset": 0, "length": 5, "style": "Bold"},
						},
					},
				},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	want := "**Hello** *brave* world"
	if !strings.Contains(got, want) {
		t.Errorf("want %q in output:\n%s", want, got)
	}
}

// TestArticleToMarkdown_InlineStyleRangeClamped verifies that ranges extending
// past the end of the text are clamped instead of panicking.
func TestArticleToMarkdown_InlineStyleRangeClamped(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type": "unstyled",
						"text": "Hi",
						"inlineStyleRanges": []interface{}{
							map[string]interface{}{"offset": 0, "length": 100, "style": "Bold"},
							map[string]interface{}{"offset": 50, "length": 5, "style": "Italic"},
						},
					},
				},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	if want := "**Hi**"; !strings.Contains(got, want) {
		t.Errorf("want %q in output:\n%s", want, got)
	}
}

// TestArticleToMarkdown_NumericMediaID verifies that numeric media IDs are
// formatted without 32-bit int truncation and resolve inline media.
func TestArticleToMarkdown_NumericMediaID(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"media_entities": []interface{}{
				map[string]interface{}{
					"media_id": float64(1234567890123),
					"media_info": map[string]interface{}{
						"original_img_url": "https://example.com/numeric.png",
					},
				},
			},
			"content_state": map[string]interface{}{
				"blocks": []interface{}{
					map[string]interface{}{
						"type": "atomic",
						"entityRanges": []interface{}{
							map[string]interface{}{"key": float64(0), "offset": 0, "length": 1},
						},
					},
				},
				"entityMap": []interface{}{
					map[string]interface{}{
						"key": float64(0),
						"value": map[string]interface{}{
							"type": "MEDIA",
							"data": map[string]interface{}{
								"mediaItems": []interface{}{
									map[string]interface{}{"mediaId": float64(1234567890123)},
								},
							},
						},
					},
				},
			},
		},
	}

	got := utils.ArticleToMarkdown(article)
	want := "![](https://example.com/numeric.png)"
	if !strings.Contains(got, want) {
		t.Errorf("want %q in output:\n%s", want, got)
	}
}

func TestExtractArticleMetadata(t *testing.T) {
	article := map[string]interface{}{
		"result": map[string]interface{}{
			"title":           "Test Article",
			"lifecycle_state": "published",
			"cover_media": map[string]interface{}{
				"media_info": map[string]interface{}{
					"original_img_url": "https://example.com/image.jpg",
				},
			},
		},
	}

	metadata := utils.ExtractArticleMetadata(article)

	if title, ok := metadata["title"].(string); !ok || title != "Test Article" {
		t.Errorf("ExtractArticleMetadata() Title = %v, want %v", metadata["title"], "Test Article")
	}

	if state, ok := metadata["lifecycle_state"].(string); !ok || state != "published" {
		t.Errorf("ExtractArticleMetadata() LifecycleState = %v, want %v", metadata["lifecycle_state"], "published")
	}

	if coverURL, ok := metadata["cover_image_url"].(string); !ok || coverURL != "https://example.com/image.jpg" {
		t.Errorf("ExtractArticleMetadata() CoverImageURL = %v, want %v", metadata["cover_image_url"], "https://example.com/image.jpg")
	}
}

func TestExtractArticleMetadata_NoCover(t *testing.T) {
	article := map[string]interface{}{
		"title":           "Simple Article",
		"lifecycle_state": "draft",
	}

	metadata := utils.ExtractArticleMetadata(article)

	if title, ok := metadata["title"].(string); !ok || title != "Simple Article" {
		t.Errorf("ExtractArticleMetadata() Title = %v, want %v", metadata["title"], "Simple Article")
	}

	if coverURL, ok := metadata["cover_image_url"].(string); ok && coverURL != "" {
		t.Errorf("ExtractArticleMetadata() CoverImageURL should be empty, got %v", coverURL)
	}
}
