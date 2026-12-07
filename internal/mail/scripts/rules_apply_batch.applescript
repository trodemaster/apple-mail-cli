tell application "Mail"
	set targetMailbox to mailbox {{q .MailboxName}} of account {{q .AccountName}}
	set beforeCount to count of messages of targetMailbox
	set startIdx to {{.Start}}
	if startIdx > beforeCount then return "0"
	set endIdx to startIdx + {{.BatchSize}} - 1
	if endIdx > beforeCount then set endIdx to beforeCount
	set batch to messages startIdx through endIdx of targetMailbox
	perform mail action with messages batch
	set afterCount to count of messages of targetMailbox
	return (beforeCount - afterCount) as string
end tell
