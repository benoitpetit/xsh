package cmd

import (
	"fmt"
	"os"

	"github.com/benoitpetit/xsh/core"
	"github.com/benoitpetit/xsh/display"
	"github.com/benoitpetit/xsh/models"
	"github.com/benoitpetit/xsh/utils"
	"github.com/spf13/cobra"
)

var (
	tweetThread         bool
	tweetCount          int
	exportArticle       string
	articleExportFormat string

	// Bookmarks filter flags
	bookmarksFilter    string
	bookmarksTopN      int
	bookmarksThreshold float64

	// Bookmarks pagination flags
	bookmarksCursor   string
	bookmarksPageJSON bool
)

// tweetCmd represents the tweet command (parent for tweet operations)
var tweetCmd = &cobra.Command{
	Use:   "tweet",
	Short: "Tweet operations - view, post, like, retweet, etc.",
	Long: `View tweets and perform tweet operations.

Examples:
  xsh tweet view 1234567890                # View a specific tweet
  xsh tweet get 1234567890                 # Fetch only that tweet, without its thread
  xsh tweet view 1234567890 --thread       # View tweet with replies as thread tree
  xsh tweet view 1234567890 --export article.json --export-format json
  xsh tweet post "Hello world"             # Post a new tweet
  xsh tweet note --file essay.txt          # Publish a long-form Note Tweet
  xsh tweet like 1234567890                # Like a tweet
  xsh tweet unlike 1234567890              # Unlike a tweet
  xsh tweet retweet 1234567890             # Retweet
  xsh tweet unretweet 1234567890           # Undo retweet
  xsh tweet bookmark 1234567890            # Bookmark a tweet
  xsh tweet unbookmark 1234567890          # Remove bookmark
  xsh tweet delete 1234567890              # Delete your tweet

Note Tweet publication and list metadata updates require explicit confirmation.`,
}

// tweetViewCmd views a tweet and its thread
var tweetViewCmd = &cobra.Command{
	Use:   "view [id]",
	Short: "View a tweet and its thread",
	Long: `View a tweet and its thread. 
	
For tweets containing articles (long-form content), use --export to save as Markdown
(the default) or JSON:
  xsh tweet view <id> --export article.md
  xsh tweet view <id> --export article.json --export-format json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := validateArticleExportOptions(exportArticle, articleExportFormat); err != nil {
			return err
		}
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		tweets, err := core.GetTweetDetail(client, args[0], tweetCount)
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to fetch tweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		if len(tweets) == 0 {
			fmt.Println(display.Error(fmt.Sprintf("Tweet %s not found", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		// Get focal tweet
		var focal *models.Tweet
		for _, t := range tweets {
			if t.ID == args[0] {
				focal = t
				break
			}
		}
		if focal == nil {
			focal = tweets[0]
		}

		// Check for article and handle export
		if exportArticle != "" {
			articleData, err := core.GetArticle(client, args[0])
			if err != nil {
				fmt.Println(display.Error(fmt.Sprintf("Failed to fetch article: %v", err)))
				abortCommand(core.ExitError)
				return nil
			}
			if articleData == nil {
				fmt.Println(display.Warning("No article found in this tweet"))
				abortCommand(core.ExitError)
				return nil
			}

			if err := writeArticleExport(articleData, focal, exportArticle, articleExportFormat); err != nil {
				fmt.Println(display.Error(fmt.Sprintf("Failed to export article: %v", err)))
				abortCommand(core.ExitError)
				return nil
			}

			fmt.Println(display.Success(fmt.Sprintf("Article exported as %s to %s", articleExportFormat, exportArticle)))
			return nil
		}

		// Check if this is an article tweet (for display purposes)
		articleData, _ := core.GetArticle(client, args[0])

		if isJSONMode() {
			outputJSON(tweets)
		} else if isYAMLMode() {
			outputYAML(tweets)
		} else if tweetThread {
			// Show thread as tree structure
			fmt.Println(display.FormatThread(tweets, args[0]))
		} else if articleData != nil {
			// Display article
			metadata := utils.ExtractArticleMetadata(articleData)
			contentMD := utils.ArticleToMarkdown(articleData)
			fmt.Println(display.FormatArticle(
				models.GetString(metadata, "title"),
				focal.AuthorHandle,
				contentMD,
				focal.Engagement,
			))
		} else {
			// Default: show only the focal tweet in simple style
			fmt.Println(display.FormatSingleTweet(focal))
		}

		return nil
	},
}

// tweetPostCmd posts a new tweet
var tweetPostCmd = &cobra.Command{
	Use:   "post [text]",
	Short: "Post a new tweet",
	Args:  cobra.ExactArgs(1),
	Long: `Post a new tweet, optionally with images (up to 4) or a poll.

Examples:
  xsh tweet post "Hello world!"
  xsh tweet post "Check this out" --image photo.jpg
  xsh tweet post "My photos" -i img1.jpg -i img2.jpg -i img3.jpg
  xsh tweet post "Replying" --reply-to 1234567890
  xsh tweet post "Quoting" --quote https://x.com/user/status/1234567890
  xsh tweet post "What's better?" --poll "Option A" --poll "Option B"
  xsh tweet post "Vote!" --poll "Yes" --poll "No" --poll "Maybe" --poll-duration 1440`,
	RunE: func(cmd *cobra.Command, args []string) error {
		text, valid := utils.ValidateTweetTextWithLimit(args[0], 280)
		if !valid {
			fmt.Println(display.Error("Tweet text is empty or exceeds 280 characters"))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		replyTo, _ := cmd.Flags().GetString("reply-to")
		quote, _ := cmd.Flags().GetString("quote")
		images, _ := cmd.Flags().GetStringArray("image")
		pollChoices, _ := cmd.Flags().GetStringArray("poll")
		pollDuration, _ := cmd.Flags().GetInt("poll-duration")

		if replyTo != "" && !utils.ValidateTweetID(replyTo) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid reply-to tweet ID: %s", replyTo)))
			abortCommand(core.ExitError)
			return nil
		}

		// Validate poll choices
		if len(pollChoices) > 0 && (len(pollChoices) < 2 || len(pollChoices) > 4) {
			fmt.Println(display.Error("Polls require 2-4 choices"))
			abortCommand(core.ExitError)
			return nil
		}

		// Images and polls are mutually exclusive
		if len(pollChoices) > 0 && len(images) > 0 {
			fmt.Println(display.Error("Cannot attach both images and a poll to the same tweet"))
			abortCommand(core.ExitError)
			return nil
		}

		// Validate max images
		if len(images) > 4 {
			fmt.Println(display.Error(fmt.Sprintf("Too many images: %d (max 4)", len(images))))
			abortCommand(core.ExitError)
			return nil
		}

		// Upload media if provided
		var mediaIDs []string
		if len(images) > 0 {
			if verbose {
				fmt.Println(display.Action("Uploading", fmt.Sprintf("%d image(s)", len(images))))
			}
			for _, imgPath := range images {
				mediaID, err := core.UploadMediaFile(client, imgPath)
				if err != nil {
					fmt.Println(display.Error(fmt.Sprintf("Failed to upload image %s: %v", imgPath, err)))
					abortCommand(core.ExitError)
					return nil
				}
				mediaIDs = append(mediaIDs, mediaID)
				if verbose {
					fmt.Println(display.Info(fmt.Sprintf("  Uploaded: %s → %s", imgPath, mediaID[:8]+"...")))
				}
			}
		}

		// Create poll card if poll choices provided
		var cardURI string
		if len(pollChoices) > 0 {
			if verbose {
				fmt.Println(display.Action("Creating", fmt.Sprintf("poll with %d choices", len(pollChoices))))
			}
			uri, err := core.CreatePollCard(client, pollChoices, pollDuration)
			if err != nil {
				fmt.Println(display.Error(fmt.Sprintf("Failed to create poll: %v", err)))
				abortCommand(core.ExitError)
				return nil
			}
			cardURI = uri
			if verbose {
				fmt.Println(display.Info(fmt.Sprintf("  Poll card: %s", cardURI)))
			}
		}

		result, err := core.CreateTweet(client, text, replyTo, quote, mediaIDs, cardURI)
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to post tweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		outputData := result
		if len(mediaIDs) > 0 {
			outputData["media_ids"] = mediaIDs
		}
		output(outputData, func() {
			tweetID := extractTweetIDFromResult(result)
			suffix := ""
			if len(mediaIDs) > 0 {
				suffix = fmt.Sprintf(" with %d image(s)", len(mediaIDs))
			} else if len(pollChoices) > 0 {
				suffix = fmt.Sprintf(" with %d-choice poll", len(pollChoices))
			}
			if tweetID != "" {
				fmt.Println(display.Success(fmt.Sprintf("Tweet posted%s! ID: %s", suffix, tweetID)))
				fmt.Println(display.Info(fmt.Sprintf("  URL: https://x.com/i/web/status/%s", tweetID)))
			} else {
				fmt.Println(display.Success(fmt.Sprintf("Tweet posted%s!", suffix)))
			}
		})

		return nil
	},
}

// tweetNoteCmd publishes a long-form Note Tweet with explicit confirmation.
var tweetNoteCmd = &cobra.Command{
	Use:   "note [text]",
	Short: "Publish a long-form post",
	Long: `Publish a long-form Note Tweet (up to 25,000 characters for eligible accounts).

Provide the content as an argument or with --file. JSON mode requires --force.

Examples:
  xsh tweet note "A longer post..."
  xsh tweet note --file essay.txt --force --json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		file, _ := cmd.Flags().GetString("file")
		if len(args) == 0 && file == "" {
			fmt.Println(display.Error("Provide note content or --file"))
			abortCommand(core.ExitError)
		}
		if len(args) > 0 && file != "" {
			fmt.Println(display.Error("Use either note text or --file, not both"))
			abortCommand(core.ExitError)
		}

		content := ""
		if file != "" {
			data, err := os.ReadFile(file)
			if err != nil {
				fmt.Println(display.Error(fmt.Sprintf("Failed to read note file: %v", err)))
				abortCommand(core.ExitError)
			}
			content = string(data)
		} else {
			content = args[0]
		}

		force, _ := cmd.Flags().GetBool("force")
		if isJSONMode() && !force {
			fmt.Println(display.Error("JSON mode requires --force for Note Tweet publication"))
			abortCommand(core.ExitError)
		}
		if !force {
			fmt.Printf("Publish Note Tweet (%d characters)? [y/N] ", len([]rune(content)))
			var response string
			_, _ = fmt.Scanln(&response)
			if response != "y" && response != "Y" {
				fmt.Println(display.Warning("Cancelled"))
				return nil
			}
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
		}
		defer client.Close()

		result, err := core.CreateNoteTweet(client, content, nil)
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to publish Note Tweet: %v", err)))
			abortCommand(core.ExitError)
		}
		output(result, func() {
			id := extractTweetIDFromResult(result)
			if id != "" {
				fmt.Println(display.Success(fmt.Sprintf("Note Tweet published! ID: %s", id)))
				return
			}
			fmt.Println(display.Success("Note Tweet published!"))
		})

		return nil
	},
}

// tweetDeleteCmd deletes a tweet
var tweetDeleteCmd = &cobra.Command{
	Use:   "delete [id]",
	Short: "Delete your tweet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		force, _ := cmd.Flags().GetBool("force")
		if !force && !isJSONMode() {
			fmt.Printf("Delete tweet %s? [y/N] ", args[0])
			var confirm string
			fmt.Scanln(&confirm)
			if confirm != "y" && confirm != "Y" {
				fmt.Println(display.Warning("Aborted."))
				return nil
			}
		}

		result, err := core.DeleteTweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to delete tweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Deleted tweet %s", args[0])))
		})

		return nil
	},
}

// tweetLikeCmd likes a tweet
var tweetLikeCmd = &cobra.Command{
	Use:   "like [id]",
	Short: "Like a tweet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		result, err := core.LikeTweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to like tweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Liked tweet %s", args[0])))
		})

		return nil
	},
}

// tweetUnlikeCmd unlikes a tweet
var tweetUnlikeCmd = &cobra.Command{
	Use:   "unlike [id]",
	Short: "Unlike a tweet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		result, err := core.UnlikeTweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to unlike tweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Unliked tweet %s", args[0])))
		})

		return nil
	},
}

// tweetRetweetCmd retweets a tweet
var tweetRetweetCmd = &cobra.Command{
	Use:   "retweet [id]",
	Short: "Retweet a tweet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		result, err := core.Retweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to retweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Retweeted %s", args[0])))
		})

		return nil
	},
}

// tweetUnretweetCmd undoes a retweet
var tweetUnretweetCmd = &cobra.Command{
	Use:   "unretweet [id]",
	Short: "Undo a retweet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		result, err := core.Unretweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to unretweet: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Unretweeted %s", args[0])))
		})

		return nil
	},
}

// tweetBookmarkCmd bookmarks a tweet
var tweetBookmarkCmd = &cobra.Command{
	Use:   "bookmark [id]",
	Short: "Bookmark a tweet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		result, err := core.BookmarkTweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to bookmark: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Bookmarked tweet %s", args[0])))
		})

		return nil
	},
}

// tweetUnbookmarkCmd removes a bookmark
var tweetUnbookmarkCmd = &cobra.Command{
	Use:   "unbookmark [id]",
	Short: "Remove a bookmark",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidateTweetID(args[0]) {
			fmt.Println(display.Error(fmt.Sprintf("Invalid tweet ID: %s", args[0])))
			abortCommand(core.ExitError)
			return nil
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		result, err := core.UnbookmarkTweet(client, args[0])
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to unbookmark: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		output(result, func() {
			fmt.Println(display.Success(fmt.Sprintf("Unbookmarked tweet %s", args[0])))
		})

		return nil
	},
}

// fetchBookmarkPages collects bookmarks across pages, following the bottom
// cursor returned by the timeline. It stops when the API reports no more
// results, after two consecutive empty pages, or after pages iterations, and
// caps the result at count*pages tweets. A single empty page can be transient
// while X settles the timeline, so it does not end the walk on its own.
func fetchBookmarkPages(
	fetch func(count int, cursor string) (*models.TimelineResponse, error),
	count, pages int,
	cursor string,
) ([]*models.Tweet, string, bool, error) {
	allTweets := []*models.Tweet{}
	hasMore := false
	emptyStreak := 0
	limit := count * pages

	for range pages {
		response, err := fetch(count, cursor)
		if err != nil {
			return nil, "", false, err
		}
		if response == nil {
			break
		}
		cursor = response.CursorBottom
		hasMore = response.HasMore
		if len(response.Tweets) == 0 {
			emptyStreak++
			if emptyStreak >= 2 || !hasMore || cursor == "" {
				cursor = ""
				hasMore = false
				break
			}
			continue
		}
		emptyStreak = 0
		allTweets = append(allTweets, response.Tweets...)
		if !hasMore || len(allTweets) >= limit {
			break
		}
	}

	if len(allTweets) > limit {
		allTweets = allTweets[:limit]
	}

	return allTweets, cursor, hasMore, nil
}

// bookmarksCmd views your bookmarks
var bookmarksCmd = &cobra.Command{
	Use:   "bookmarks",
	Short: "View your bookmarks",
	RunE: func(cmd *cobra.Command, args []string) error {
		count, _ := cmd.Flags().GetInt("count")
		pages, _ := cmd.Flags().GetInt("pages")
		if err := validatePaginationArgs(count, pages); err != nil {
			return err
		}

		client, err := getClient("")
		if err != nil {
			fmt.Println(display.Error(err.Error()))
			abortCommand(core.ExitAuthError)
			return nil
		}
		defer client.Close()

		tweets, cursor, hasMore, err := fetchBookmarkPages(func(count int, cursor string) (*models.TimelineResponse, error) {
			return core.GetBookmarks(client, count, cursor)
		}, count, pages, bookmarksCursor)
		if err != nil {
			fmt.Println(display.Error(fmt.Sprintf("Failed to fetch bookmarks: %v", err)))
			abortCommand(core.ExitError)
			return nil
		}

		if cursor != "" && !isJSONMode() && !isYAMLMode() && !isCompactMode() {
			fmt.Fprintln(runtimeError(), display.Info(fmt.Sprintf("Next cursor: %s", cursor)))
		}

		// Apply filter if specified
		filteredTweets := tweets
		if bookmarksFilter != "" {
			cfg, _ := core.LoadConfig()
			filteredTweets = utils.FilterTweets(filteredTweets, bookmarksFilter, bookmarksThreshold, bookmarksTopN, &cfg.Filter)
		}

		humanOutput := func() {
			fmt.Println(display.FormatTweetList(filteredTweets))
		}
		if bookmarksPageJSON {
			return outputPage(filteredTweets, cursor, hasMore, humanOutput)
		}
		return output(filteredTweets, humanOutput)
	},
}

// extractTweetIDFromResult extracts the tweet ID from API response
func extractTweetIDFromResult(result map[string]interface{}) string {
	if result == nil {
		return ""
	}

	if data, ok := result["data"].(map[string]interface{}); ok {
		for _, operation := range []string{"create_tweet", "create_note_tweet"} {
			createTweet, ok := data[operation].(map[string]interface{})
			if !ok {
				continue
			}
			if tweetResults, ok := createTweet["tweet_results"].(map[string]interface{}); ok {
				if result, ok := tweetResults["result"].(map[string]interface{}); ok {
					// Try rest_id first
					if restID, ok := result["rest_id"].(string); ok && restID != "" {
						return restID
					}
					// Fallback to legacy.id_str
					if legacy, ok := result["legacy"].(map[string]interface{}); ok {
						if idStr, ok := legacy["id_str"].(string); ok && idStr != "" {
							return idStr
						}
					}
				}
			}
		}
	}

	return ""
}

func init() {
	rootCmd.AddCommand(tweetCmd)
	rootCmd.AddCommand(bookmarksCmd)

	// Add subcommands to tweet
	tweetCmd.AddCommand(tweetViewCmd)
	tweetCmd.AddCommand(tweetGetCmd)
	tweetCmd.AddCommand(tweetPostCmd)
	tweetCmd.AddCommand(tweetNoteCmd)
	tweetCmd.AddCommand(tweetDeleteCmd)
	tweetCmd.AddCommand(tweetLikeCmd)
	tweetCmd.AddCommand(tweetUnlikeCmd)
	tweetCmd.AddCommand(tweetRetweetCmd)
	tweetCmd.AddCommand(tweetUnretweetCmd)
	tweetCmd.AddCommand(tweetBookmarkCmd)
	tweetCmd.AddCommand(tweetUnbookmarkCmd)

	tweetViewCmd.Flags().BoolVar(&tweetThread, "thread", false, "Show tweet with all replies as a thread tree")
	tweetViewCmd.Flags().IntVarP(&tweetCount, "count", "n", 20, "Number of tweets/comments to fetch (max 100)")
	tweetViewCmd.Flags().StringVarP(&exportArticle, "export", "o", "", "Export article to a file (for tweets containing long-form articles)")
	tweetViewCmd.Flags().StringVar(&articleExportFormat, "export-format", "markdown", "Article export format: markdown or json")
	tweetPostCmd.Flags().String("reply-to", "", "Tweet ID to reply to")
	tweetPostCmd.Flags().String("quote", "", "Tweet URL to quote")
	tweetPostCmd.Flags().StringArrayP("image", "i", nil, "Image to attach (can be used multiple times, max 4)")
	tweetPostCmd.Flags().StringArrayP("poll", "p", nil, "Poll choice (use 2-4 times for poll options)")
	tweetPostCmd.Flags().Int("poll-duration", 1440, "Poll duration in minutes (default 1440 = 24h, max 10080 = 7 days)")
	tweetNoteCmd.Flags().String("file", "", "Read note content from a file")
	tweetNoteCmd.Flags().BoolP("force", "f", false, "Skip confirmation (required with --json)")
	tweetDeleteCmd.Flags().BoolP("force", "f", false, "Skip confirmation")
	bookmarksCmd.Flags().IntP("count", "n", 20, "Number of tweets per page")
	bookmarksCmd.Flags().IntP("pages", "p", 1, "Number of pages to fetch")
	bookmarksCmd.Flags().StringVar(&bookmarksCursor, "cursor", "", "Pagination cursor from previous response")
	bookmarksCmd.Flags().BoolVar(&bookmarksPageJSON, "page-json", false, "Include cursor pagination metadata in structured output (--json, --yaml, or --compact)")
	bookmarksCmd.Flags().StringVar(&bookmarksFilter, "filter", "", "Filter: all, top, score")
	bookmarksCmd.Flags().IntVar(&bookmarksTopN, "top", 10, "Top N for filter mode")
	bookmarksCmd.Flags().Float64Var(&bookmarksThreshold, "threshold", 0.0, "Score threshold")
}
