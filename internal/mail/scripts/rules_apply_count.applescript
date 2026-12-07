tell application "Mail"
	set targetMailbox to mailbox {{q .MailboxName}} of account {{q .AccountName}}
	return (count of messages of targetMailbox) as string
end tell
