package models

import "testing"

func TestTweetFromAPIResultReadsModernAuthorFields(t *testing.T) {
	result := map[string]interface{}{
		"rest_id": "tweet-123",
		"legacy":  map[string]interface{}{"full_text": "A test post"},
		"core": map[string]interface{}{
			"user_results": map[string]interface{}{
				"result": map[string]interface{}{
					"rest_id": "user-456",
					"core": map[string]interface{}{
						"name":        "Modern Author",
						"screen_name": "modern_author",
					},
					"verification": map[string]interface{}{"is_blue_verified": true},
					"legacy":       nil,
				},
			},
		},
	}

	tweet := TweetFromAPIResult(result)
	if tweet == nil {
		t.Fatal("TweetFromAPIResult() returned nil")
	}
	if tweet.AuthorID != "user-456" || tweet.AuthorName != "Modern Author" || tweet.AuthorHandle != "modern_author" {
		t.Errorf("author = %q/%q/%q, want user-456/Modern Author/modern_author", tweet.AuthorID, tweet.AuthorName, tweet.AuthorHandle)
	}
	if !tweet.AuthorVerified {
		t.Error("AuthorVerified = false, want true from verification.is_blue_verified")
	}
}

// noteTweetResult builds a GraphQL tweet result for a long-form (Note Tweet) post.
// legacy.full_text is only the truncated preview; note_tweet holds the complete text.
func noteTweetResult(fullText string, noteURLs []interface{}) map[string]interface{} {
	return map[string]interface{}{
		"rest_id": "2126669252115439924",
		"legacy": map[string]interface{}{
			"full_text": "…自分は、Consensus",
			"entities": map[string]interface{}{
				"urls": []interface{}{
					map[string]interface{}{
						"url":          "https://t.co/legacy",
						"expanded_url": "https://legacy.example.com",
					},
				},
			},
		},
		"core": map[string]interface{}{
			"user_results": map[string]interface{}{
				"result": map[string]interface{}{
					"rest_id": "user-789",
					"core": map[string]interface{}{
						"name":        "Koukyosyumei",
						"screen_name": "Koukyosyumei",
					},
				},
			},
		},
		"note_tweet": map[string]interface{}{
			"note_tweet_results": map[string]interface{}{
				"result": map[string]interface{}{
					"text": fullText,
					"entity_set": map[string]interface{}{
						"urls": noteURLs,
					},
				},
			},
		},
	}
}

func TestTweetFromAPIResultUsesNoteTweetText(t *testing.T) {
	fullText := "Consensus Protocolの正しさの証明をしてみたりとか、zk DSLを作ってみたりとかが、でかかった。"
	result := noteTweetResult(fullText, []interface{}{})

	tweet := TweetFromAPIResult(result)
	if tweet == nil {
		t.Fatal("TweetFromAPIResult() returned nil")
	}
	if tweet.Text != fullText {
		t.Errorf("Text = %q, want the full note_tweet text %q", tweet.Text, fullText)
	}
}

func TestTweetFromAPIResultExpandsNoteTweetURLs(t *testing.T) {
	noteURLs := []interface{}{
		map[string]interface{}{
			"url":          "https://t.co/note",
			"expanded_url": "https://note.example.com/article",
		},
	}
	result := noteTweetResult("詳しくは https://t.co/note を読んでください", noteURLs)

	tweet := TweetFromAPIResult(result)
	if tweet == nil {
		t.Fatal("TweetFromAPIResult() returned nil")
	}
	want := "詳しくは https://note.example.com/article を読んでください"
	if tweet.Text != want {
		t.Errorf("Text = %q, want URLs expanded with note_tweet entity_set: %q", tweet.Text, want)
	}
}

func TestTweetFromAPIResultKeepsLegacyTextWhenNoteTextIsShorter(t *testing.T) {
	legacyText := "This legacy preview is longer than the note text"
	result := noteTweetResult("short", []interface{}{})
	result["legacy"].(map[string]interface{})["full_text"] = legacyText

	tweet := TweetFromAPIResult(result)
	if tweet == nil {
		t.Fatal("TweetFromAPIResult() returned nil")
	}
	if tweet.Text != legacyText {
		t.Errorf("Text = %q, want the longer legacy text %q", tweet.Text, legacyText)
	}
}
