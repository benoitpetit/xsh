package core

// unwrapTweetResult returns the underlying tweet map for a result wrapped in
// TweetWithVisibilityResults, or the original result for any other type.
func unwrapTweetResult(result map[string]interface{}) map[string]interface{} {
	if typeName, ok := result["__typename"].(string); ok && typeName == "TweetWithVisibilityResults" {
		if tweet, ok := result["tweet"].(map[string]interface{}); ok {
			return tweet
		}
	}
	return result
}
