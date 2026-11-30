package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// loadArticleFixture loads a JSON fixture from testdata/articles.
func loadArticleFixture(t *testing.T, name string) map[string]interface{} {
	t.Helper()
	path := filepath.Join("..", "testdata", "articles", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read fixture %s: %v", name, err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("failed to unmarshal fixture %s: %v", name, err)
	}
	return result
}

func TestGetArticle(t *testing.T) {
	t.Run("tweet_results_full", func(t *testing.T) {
		client := &XClient{}
		fixture := loadArticleFixture(t, "tweet_results_full.json")
		var capturedOperation string
		var capturedVariables map[string]interface{}
		var capturedToggles map[string]bool

		client.requestWithOperationHook = func(method, urlStr string, params, jsonData map[string]interface{}, maxRetries int, referer, operation string) (map[string]interface{}, error) {
			capturedOperation = operation
			if variables, ok := params["variables"].(map[string]interface{}); ok {
				capturedVariables = variables
			}
			if toggles, ok := params["fieldToggles"].(map[string]bool); ok {
				capturedToggles = toggles
			}
			return fixture, nil
		}

		articleData, err := GetArticle(client, "2117512471930167377")
		if err != nil {
			t.Fatalf("GetArticle returned error: %v", err)
		}
		if articleData == nil {
			t.Fatalf("GetArticle returned nil article data")
		}

		// Assert operation name
		if capturedOperation != "TweetResultsByRestIds" {
			t.Errorf("expected operation TweetResultsByRestIds, got %q", capturedOperation)
		}

		// Assert tweetIds variable
		tweetIds, ok := capturedVariables["tweetIds"]
		if !ok {
			t.Fatalf("capturedVariables missing tweetIds key: %v", capturedVariables)
		}
		if !reflect.DeepEqual(tweetIds, []string{"2117512471930167377"}) {
			t.Errorf("expected tweetIds == [\"2117512471930167377\"], got %v (%T)", tweetIds, tweetIds)
		}

		// Assert field toggles are true
		if capturedToggles == nil {
			t.Fatalf("capturedToggles is nil")
		}
		if v, ok := capturedToggles["withArticlePlainText"]; !ok || !v {
			t.Errorf("expected withArticlePlainText == true, got %v", capturedToggles)
		}
		if v, ok := capturedToggles["withArticleRichContentState"]; !ok || !v {
			t.Errorf("expected withArticleRichContentState == true, got %v", capturedToggles)
		}

		// Assert article data structure: should have result.content_state.blocks with 3 entries
		result, ok := articleData["result"].(map[string]interface{})
		if !ok {
			t.Fatalf("articleData missing result key or not a map: %v", articleData)
		}
		contentState, ok := result["content_state"].(map[string]interface{})
		if !ok {
			t.Fatalf("result missing content_state key or not a map: %v", result)
		}
		blocks, ok := contentState["blocks"].([]interface{})
		if !ok {
			t.Fatalf("content_state missing blocks key or not an array: %v", contentState)
		}
		if len(blocks) != 3 {
			t.Errorf("expected 3 blocks, got %d", len(blocks))
		}
	})

	t.Run("tweet_with_visibility_results", func(t *testing.T) {
		// TweetWithVisibilityResults wraps the tweet under result.tweet
		fixture := map[string]interface{}{
			"data": map[string]interface{}{
				"tweetResult": []interface{}{
					map[string]interface{}{
						"result": map[string]interface{}{
							"__typename": "TweetWithVisibilityResults",
							"tweet": map[string]interface{}{
								"__typename": "Tweet",
								"rest_id":    "1234567890",
								"article": map[string]interface{}{
									"article_results": map[string]interface{}{
										"result": map[string]interface{}{
											"rest_id": "article-456",
											"title":   "Visibility Results Article",
											"content_state": map[string]interface{}{
												"blocks": []interface{}{
													map[string]interface{}{"type": "header-two", "text": "Header"},
													map[string]interface{}{"type": "unstyled", "text": "Body"},
												},
												"entityMap": []interface{}{},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		client := &XClient{}
		client.requestWithOperationHook = func(method, urlStr string, params, jsonData map[string]interface{}, maxRetries int, referer, operation string) (map[string]interface{}, error) {
			return fixture, nil
		}

		articleData, err := GetArticle(client, "1234567890")
		if err != nil {
			t.Fatalf("GetArticle returned error: %v", err)
		}
		if articleData == nil {
			t.Fatalf("GetArticle returned nil article data")
		}

		result, ok := articleData["result"].(map[string]interface{})
		if !ok {
			t.Fatalf("articleData missing result key: %v", articleData)
		}
		contentState, ok := result["content_state"].(map[string]interface{})
		if !ok {
			t.Fatalf("result missing content_state: %v", result)
		}
		blocks := contentState["blocks"].([]interface{})
		if len(blocks) != 2 {
			t.Errorf("expected 2 blocks, got %d", len(blocks))
		}
	})

	t.Run("legacy_threaded_conversation", func(t *testing.T) {
		// Legacy shape: data.threaded_conversation_with_injections_v2
		fixture := map[string]interface{}{
			"data": map[string]interface{}{
				"threaded_conversation_with_injections_v2": map[string]interface{}{
					"instructions": []interface{}{
						map[string]interface{}{
							"entries": []interface{}{
								map[string]interface{}{
									"content": map[string]interface{}{
										"itemContent": map[string]interface{}{
											"tweet_results": map[string]interface{}{
												"result": map[string]interface{}{
													"__typename": "Tweet",
													"rest_id":    "9876543210",
													"article": map[string]interface{}{
														"article_results": map[string]interface{}{
															"result": map[string]interface{}{
																"rest_id": "article-789",
																"title":   "Legacy Article",
																"content_state": map[string]interface{}{
																	"blocks": []interface{}{
																		map[string]interface{}{"type": "unstyled", "text": "Legacy body"},
																	},
																	"entityMap": []interface{}{},
																},
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		client := &XClient{}
		client.requestWithOperationHook = func(method, urlStr string, params, jsonData map[string]interface{}, maxRetries int, referer, operation string) (map[string]interface{}, error) {
			return fixture, nil
		}

		articleData, err := GetArticle(client, "9876543210")
		if err != nil {
			t.Fatalf("GetArticle returned error: %v", err)
		}
		if articleData == nil {
			t.Fatalf("GetArticle returned nil article data")
		}

		result, ok := articleData["result"].(map[string]interface{})
		if !ok {
			t.Fatalf("articleData missing result key: %v", articleData)
		}
		contentState, ok := result["content_state"].(map[string]interface{})
		if !ok {
			t.Fatalf("result missing content_state: %v", result)
		}
		blocks := contentState["blocks"].([]interface{})
		if len(blocks) != 1 {
			t.Errorf("expected 1 block, got %d", len(blocks))
		}
	})
}

func TestExtractArticleFromTweetDataUnwrapsVisibilityResults(t *testing.T) {
	data := map[string]interface{}{
		"data": map[string]interface{}{
			"threaded_conversation_with_injections_v2": map[string]interface{}{
				"instructions": []interface{}{
					map[string]interface{}{
						"entries": []interface{}{
							map[string]interface{}{
								"content": map[string]interface{}{
									"itemContent": map[string]interface{}{
										"tweet_results": map[string]interface{}{
											"result": map[string]interface{}{
												"__typename": "TweetWithVisibilityResults",
												"tweet": map[string]interface{}{
													"__typename": "Tweet",
													"article": map[string]interface{}{
														"article_results": map[string]interface{}{
															"result": map[string]interface{}{
																"title": "Legacy Wrapped Article",
															},
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	article := extractArticleFromTweetData(data)
	if article == nil {
		t.Fatal("extractArticleFromTweetData returned nil for a wrapped legacy result")
	}
	result, ok := article["result"].(map[string]interface{})
	if !ok || result["title"] != "Legacy Wrapped Article" {
		t.Fatalf("unexpected article: %v", article)
	}
}
