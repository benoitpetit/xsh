package core

import "testing"

func TestGraphQLGetWithFieldTogglesSendsToggles(t *testing.T) {
	resetEndpointTestState()
	var seen map[string]interface{}
	client := &XClient{requestWithOperationHook: func(_, _ string, params, _ map[string]interface{}, _ int, _, _ string) (map[string]interface{}, error) {
		seen = params
		return map[string]interface{}{"data": map[string]interface{}{}}, nil
	}}
	toggles := map[string]bool{"withArticlePlainText": true, "withArticleRichContentState": true}
	if _, err := client.GraphQLGetWithFieldToggles("TweetResultsByRestIds", map[string]interface{}{}, toggles); err != nil {
		t.Fatal(err)
	}
	got, ok := seen["fieldToggles"].(map[string]bool)
	if !ok || !got["withArticlePlainText"] || !got["withArticleRichContentState"] {
		t.Fatalf("fieldToggles = %#v, want both article toggles", seen["fieldToggles"])
	}
	if _, err := client.GraphQLGet("TweetResultsByRestIds", map[string]interface{}{}); err != nil {
		t.Fatal(err)
	}
	gotDefault, _ := seen["fieldToggles"].(map[string]bool)
	if gotDefault["withArticleRichContentState"] {
		t.Fatalf("global DefaultFieldToggles was mutated: %#v", gotDefault)
	}
}
