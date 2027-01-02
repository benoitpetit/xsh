package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/benoitpetit/xsh/models"
)

func TestValidatePaginationArgsRequiresPositiveValues(t *testing.T) {
	for _, tc := range []struct {
		name       string
		count      int
		pages      int
		wantSubstr string
	}{
		{name: "zero count", count: 0, pages: 1, wantSubstr: "--count"},
		{name: "negative count", count: -1, pages: 1, wantSubstr: "--count"},
		{name: "zero pages", count: 1, pages: 0, wantSubstr: "--pages"},
		{name: "negative pages", count: 1, pages: -1, wantSubstr: "--pages"},
		{name: "product overflow", count: int(^uint(0) >> 1), pages: 2, wantSubstr: "too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validatePaginationArgs(tc.count, tc.pages)
			if err == nil {
				t.Fatal("validatePaginationArgs() returned nil")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.wantSubstr)
			}
		})
	}
	if err := validatePaginationArgs(20, 3); err != nil {
		t.Fatalf("valid pagination arguments rejected: %v", err)
	}
}

func TestPaginatedTimelinesRejectInvalidPaginationBeforeClientCreation(t *testing.T) {
	oldFeedCount, oldFeedPages := feedCount, feedPages
	oldSearchCount, oldSearchPages := searchCount, searchPages
	t.Cleanup(func() {
		feedCount, feedPages = oldFeedCount, oldFeedPages
		searchCount, searchPages = oldSearchCount, oldSearchPages
		_ = bookmarksCmd.Flags().Set("pages", "1")
	})

	feedCount, feedPages = 0, 1
	if err := feedCmd.RunE(feedCmd, nil); err == nil || !strings.Contains(err.Error(), "--count") {
		t.Fatalf("feed RunE error = %v, want a --count validation error", err)
	}

	searchCount, searchPages = 20, 0
	if err := searchCmd.RunE(searchCmd, []string{"golang"}); err == nil || !strings.Contains(err.Error(), "--pages") {
		t.Fatalf("search RunE error = %v, want a --pages validation error", err)
	}

	if err := bookmarksCmd.Flags().Set("pages", "0"); err != nil {
		t.Fatal(err)
	}
	if err := bookmarksCmd.RunE(bookmarksCmd, nil); err == nil || !strings.Contains(err.Error(), "--pages") {
		t.Fatalf("bookmarks RunE error = %v, want a --pages validation error", err)
	}
}

func bookmarkPage(ids []string, cursor string, hasMore bool) *models.TimelineResponse {
	tweets := make([]*models.Tweet, 0, len(ids))
	for _, id := range ids {
		tweets = append(tweets, &models.Tweet{ID: id})
	}
	return &models.TimelineResponse{Tweets: tweets, CursorBottom: cursor, HasMore: hasMore}
}

func TestFetchBookmarkPagesFollowsCursorUntilEnd(t *testing.T) {
	pages := []*models.TimelineResponse{
		bookmarkPage([]string{"1", "2"}, "cursor-1", true),
		bookmarkPage([]string{"3"}, "cursor-2", false),
	}
	var seenCursors []string
	tweets, cursor, hasMore, err := fetchBookmarkPages(func(_ int, cursor string) (*models.TimelineResponse, error) {
		seenCursors = append(seenCursors, cursor)
		return pages[len(seenCursors)-1], nil
	}, 2, 5, "")
	if err != nil {
		t.Fatalf("fetchBookmarkPages() error = %v", err)
	}
	if len(tweets) != 3 {
		t.Fatalf("got %d tweets, want 3", len(tweets))
	}
	if len(seenCursors) != 2 || seenCursors[0] != "" || seenCursors[1] != "cursor-1" {
		t.Fatalf("cursors seen = %v, want [\"\" \"cursor-1\"]", seenCursors)
	}
	if cursor != "cursor-2" || hasMore {
		t.Fatalf("cursor=%q hasMore=%v, want cursor-2 false", cursor, hasMore)
	}
}

func TestFetchBookmarkPagesHonorsPagesLimit(t *testing.T) {
	calls := 0
	tweets, cursor, hasMore, err := fetchBookmarkPages(func(_ int, _ string) (*models.TimelineResponse, error) {
		calls++
		return bookmarkPage([]string{"1", "2"}, "cursor-1", true), nil
	}, 2, 1, "")
	if err != nil {
		t.Fatalf("fetchBookmarkPages() error = %v", err)
	}
	if calls != 1 || len(tweets) != 2 || cursor != "cursor-1" || !hasMore {
		t.Fatalf("calls=%d tweets=%d cursor=%q hasMore=%v, want 1 2 cursor-1 true", calls, len(tweets), cursor, hasMore)
	}
}

func TestFetchBookmarkPagesContinuesAfterSingleEmptyPage(t *testing.T) {
	calls := 0
	tweets, cursor, hasMore, err := fetchBookmarkPages(func(_ int, cursor string) (*models.TimelineResponse, error) {
		calls++
		switch calls {
		case 1:
			return bookmarkPage([]string{"1", "2"}, "cursor-1", true), nil
		case 2:
			if cursor != "cursor-1" {
				t.Fatalf("page 2 cursor = %q, want cursor-1", cursor)
			}
			return bookmarkPage(nil, "cursor-2", true), nil
		default:
			if cursor != "cursor-2" {
				t.Fatalf("page 3 cursor = %q, want cursor-2", cursor)
			}
			return bookmarkPage([]string{"3"}, "cursor-3", false), nil
		}
	}, 2, 5, "")
	if err != nil {
		t.Fatalf("fetchBookmarkPages() error = %v", err)
	}
	if calls != 3 || len(tweets) != 3 || cursor != "cursor-3" || hasMore {
		t.Fatalf("calls=%d tweets=%d cursor=%q hasMore=%v, want 3 3 cursor-3 false", calls, len(tweets), cursor, hasMore)
	}
}

func TestFetchBookmarkPagesStopsAfterTwoEmptyPages(t *testing.T) {
	calls := 0
	tweets, cursor, hasMore, err := fetchBookmarkPages(func(_ int, _ string) (*models.TimelineResponse, error) {
		calls++
		if calls == 1 {
			return bookmarkPage([]string{"1", "2"}, "cursor-1", true), nil
		}
		return bookmarkPage(nil, "cursor-empty", true), nil
	}, 2, 5, "")
	if err != nil {
		t.Fatalf("fetchBookmarkPages() error = %v", err)
	}
	if calls != 3 || len(tweets) != 2 || cursor != "" || hasMore {
		t.Fatalf("calls=%d tweets=%d cursor=%q hasMore=%v, want 3 2 \"\" false", calls, len(tweets), cursor, hasMore)
	}
}

func TestFetchBookmarkPagesCapsAtCountTimesPages(t *testing.T) {
	calls := 0
	tweets, _, _, err := fetchBookmarkPages(func(_ int, _ string) (*models.TimelineResponse, error) {
		calls++
		return bookmarkPage([]string{"1", "2"}, "cursor-1", true), nil
	}, 1, 2, "")
	if err != nil {
		t.Fatalf("fetchBookmarkPages() error = %v", err)
	}
	if len(tweets) != 2 || calls != 1 {
		t.Fatalf("got %d tweets in %d calls, want 2 in 1", len(tweets), calls)
	}
}

func TestFetchBookmarkPagesReturnsFetchError(t *testing.T) {
	wantErr := errors.New("boom")
	tweets, cursor, hasMore, err := fetchBookmarkPages(func(_ int, _ string) (*models.TimelineResponse, error) {
		return nil, wantErr
	}, 2, 2, "")
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if tweets != nil || cursor != "" || hasMore {
		t.Fatalf("got tweets=%v cursor=%q hasMore=%v, want zero values", tweets, cursor, hasMore)
	}
}
