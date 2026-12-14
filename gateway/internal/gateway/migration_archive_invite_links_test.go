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
	readHandsOutAsksEveryCall(t, "discordbot", botTool("CREATE_CHANNEL_INVITE"), "answers an invite link to the server",
		map[string]any{"channel_id": "c", "max_age": 0, "max_uses": 0})
}

// GitHub's organization migration archive read is the same call for an
// organization: "Fetches the URL to a migration archive" (the tool's own
// description), which GitHub's reference answers with a redirect to the
// archive's download. With no row it's unknown and irreversible: a Card's
// count answers it, and where its app marks it read-only the person may say
// it only reads, which runs it with no ask at all. Whoever holds the URL is
// handed the organization's whole archive, so it must ask every call, like
// the user archive's row.
func TestAGitHubOrgMigrationArchiveReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "github", "GITHUB_MIGRATIONS_DOWNLOAD_ARCHIVE_FOR_ORG", "answers the organization archive's download URL",
		map[string]any{"org": "o", "migration_id": 1})
}
