package gateway

import "testing"

// GitHub's user migration archive read answers the URL that downloads the
// account's whole migration archive as a tar.gz: issues, comments, pull
// requests, reviews, attachments and more (the tool's own description,
// GitHub's reference repeated). With no row it's irreversible on its verb
// alone with a floor of write, so a Card that signs "write" for it hands out
// the archive's link with no ask. It must keep its floor and ask every call.
func TestAGitHubMigrationArchiveReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_MIGRATIONS_GET_ARCHIVE_FOR_AUTHENTICATED_USER", "answers the archive's download URL",
		map[string]any{"migration_id": 1})
}

// Discord's channel invite makes and answers an invite link: anyone holding
// it joins the server, for as long as max_age and max_uses allow. With no row
// it's irreversible on its verb alone with a floor of write, so a Card that
// signs "write" for it hands out a way in with no ask. It must keep its floor
// and ask every call.
func TestADiscordChannelInviteAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "discordbot", "DISCORDBOT_CREATE_CHANNEL_INVITE", "answers an invite link to the server",
		map[string]any{"channel_id": "c", "max_age": 0, "max_uses": 0})
}
