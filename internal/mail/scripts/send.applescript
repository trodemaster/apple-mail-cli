tell application "Mail"
	set newMsg to make new outgoing message with properties {subject:{{q .Subject}}, content:{{q .Body}}, visible:false}

	tell newMsg
		{{if .From}}set sender to {{q .From}}
		{{end}}		{{range .To}}make new to recipient at end of to recipients with properties {address:{{q .}}}
		{{end}}
		{{range .CC}}make new cc recipient at end of cc recipients with properties {address:{{q .}}}
		{{end}}
		{{range .BCC}}make new bcc recipient at end of bcc recipients with properties {address:{{q .}}}
		{{end}}
		{{range .Attachments}}make new attachment with properties {file name:(POSIX file {{q .}})} at after last paragraph
		{{end}}
	end tell

	send newMsg
end tell
return "{\"sent\":true}"
