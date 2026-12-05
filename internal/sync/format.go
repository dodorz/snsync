package sync

import (
	"strings"

	"github.com/dodorz/snsync/internal/simperium"
)

// A note has one format, and both sides of the sync record it: the local file
// carries it as the extension (.md for markdown, .txt for plain text), the
// server as its "markdown" system tag. The two have to agree, or a note pulled
// on another device would come back in a different format than the file it was
// pushed from. Changing the file's extension to another of these two names
// changes the note's format on the server, and changing the server's markdown
// tag changes the extension of the local file.
//
// Files that already exist are not converted: the comparison below is always
// against the formats recorded at the last sync (the state file's filename and
// system tags), so a legacy file whose extension and tag disagree keeps its
// name and its tag until one side actually changes.
const (
	formatMarkdown = "md"
	formatText     = "txt"
	// formatOther is a tracked file with an extension that is neither markdown
	// nor text. It keeps being that file, but a local rename to a known
	// extension still counts as a format change.
	formatOther = "other"
)

// formatOfExt returns the format a file extension stands for: "" when there is
// no extension (unknown), formatOther for anything that is not markdown/text.
func formatOfExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".md", ".markdown":
		return formatMarkdown
	case ".txt":
		return formatText
	case "":
		return ""
	default:
		return formatOther
	}
}

// formatExtension returns the extension a note of the given format is written
// with. Only md and txt are ever chosen; a note of any other format keeps the
// extension its file already has.
func formatExtension(format string) string {
	switch format {
	case formatMarkdown:
		return ".md"
	case formatText:
		return ".txt"
	}
	return ""
}

// formatFromSystemTags returns the format the server metadata declares. Every
// synced note is either markdown or plain text, so a missing tag means text.
func formatFromSystemTags(systemTags []string) string {
	if containsString(systemTags, "markdown") {
		return formatMarkdown
	}
	return formatText
}

// remoteFormat returns the format declared by the remote note's system tags. A
// remote note that was not part of this pass's index (incremental sync) says
// nothing, so the tracked format stands.
func remoteFormat(r *simperium.RemoteNote) string {
	if r == nil || r.Note.Deleted {
		return ""
	}
	return formatFromSystemTags(r.Note.SystemTags)
}

// setFormat returns systemTags with the "markdown" entry set or cleared so that
// it matches format. The input is reused when nothing needs to change, keeping
// the order stable.
func setFormat(systemTags []string, format string) []string {
	switch format {
	case formatMarkdown:
		if containsString(systemTags, "markdown") {
			return systemTags
		}
		out := make([]string, 0, len(systemTags)+1)
		out = append(out, systemTags...)
		return append(out, "markdown")
	case formatText:
		if !containsString(systemTags, "markdown") {
			return systemTags
		}
		out := make([]string, 0, len(systemTags))
		for _, t := range systemTags {
			if t != "markdown" {
				out = append(out, t)
			}
		}
		return out
	}
	// An unknown/other format says nothing about the server tag.
	return systemTags
}
