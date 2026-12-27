package state

import "testing"

// Endings of real messages, with names and subjects changed.
func TestAsks(t *testing.T) {
	for in, want := range map[string]string{
		"Done.\n\nShall I commit this?": "Shall I commit this?",
		"Fixed.\n\n**Next:** can I use your graphics card for 5 minutes once the game is closed? I would load the model. After that I'll ask you first.": "can I use your graphics card for 5 minutes once the game is closed?",
		"**Still open:** 26 folders have lost their records. Should I list what each one holds, so you can choose?":                                      "Should I list what each one holds, so you can choose?",
		"Next: reply \"update live\" and I'll restart the server. The restart cuts anything playing.":                                                    "reply \"update live\" and I'll restart the server.",
		"**Next:** when you've finished watching, reply \"card is free\" and I'll run the test.":                                                         "when you've finished watching, reply \"card is free\" and I'll run the test.",
		"Options are above.\n\nNext: reply A, B or C.":                                                                                                   "reply A, B or C.",
		"Next: tell me whether you have an always-on machine, and which one.\n\nI didn't test option 3.":                                                 "tell me whether you have an always-on machine, and which one.",
		"Next: run the 3 lines above and paste the last line of the output.":                                                                             "run the 3 lines above and paste the last line of the output.",
		"Which one?\n\n- **A:** keep it\n- **B:** drop it\n\nI recommend A.":                                                                             "Which one?",
		"- Should empty filters stay visible?\n- Or disappear?":                                                                                          "Or disappear?",
		"Login expired · Please run /login":                                                                                                              "Login expired · Please run /login",
		"Le correctif est prêt. Je le valide ?":                                                                                                          "Je le valide ?",
		"It is your call.":                                                                                                                               "It is your call.",

		"This task is finished, and there's nothing left for you to do.":                                  "",
		"Next: open that video in the app and press play.":                                                "",
		"Next: scroll through a folder on your phone and check that it feels right.":                      "",
		"Next: play one scene. If anything looks wrong, tell me what the line next to the picture says.":  "",
		"Next: pick \"Remote\" in Settings. If it says \"Not answering\", tell me and I'll look into it.": "",
		"Next: open a folder. If you also want late cards to match, say \"same frame too\".":              "",
		"Next: in the VM, run your command again and paste the first error line if it fails.":             "",
		"Next: play one scene on the live server and tell me if the voice is still early or late.":        "",
		"The improvement list is saved for next session.":                                                 "",
		"The dialog now says \"Delete it?\"":                                                              "",
		"The search now accepts `name?`":                                                                  "",
		"Added a check.\n\n```\nshall I?\n```":                                                            "",
		"> Shall I commit this?\n\nYes, committed.":                                                       "",
		"## What changed?\n\nThe parser.":                                                                 "",
		"Should it wait?\n\nI looked.\n\nIt should.\n\nSo it does now.":                                   "",
		"See http://localhost/x?y=1 for the result.":                                                      "",
		"": "",
	} {
		if got := asks(in); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}
