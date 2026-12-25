package chat

import "strings"

// What can go wrong, each with one thing to do. The app starts no login and
// no installation; the user does both in a terminal.

func notInstalled(command string) *Problem {
	if command != "" {
		return &Problem{Code: "notInstalled", Message: "앱 설정에 적힌 Claude Code를 쓸 수 없습니다: " + short(command),
			Todo: "설정 파일의 chat.command에 실행 파일의 절대 경로를 적거나 비우세요. 연 폴더 안의 것은 쓰지 않습니다."}
	}
	return &Problem{Code: "notInstalled", Message: "이 기기에서 Claude Code를 찾지 못했습니다.",
		Todo: "code.claude.com/docs/en/setup 의 방법으로 설치하고 다시 보내세요."}
}

func tooOld(k kind, version string) *Problem {
	verb := "대화할"
	if k == why {
		verb = "까닭을 물을"
	}
	return &Problem{Code: "tooOld", Message: "Claude Code(" + version + ")로는 " + verb + " 수 없습니다. 이 앱은 " + MinVersion + "부터 확인했습니다.",
		Todo: "터미널에서 claude update를 실행하고 다시 보내세요."}
}

func mismatch(k kind, what []string) *Problem {
	it := "대화가"
	if k == why {
		it = "까닭을 묻는 세션이"
	}
	return &Problem{Code: "mismatch", Message: it + " 기대한 모습이 아니어서 끝냈습니다: " + short(strings.Join(what, ", ")),
		Todo: "기기의 관리 설정이 도구나 플러그인을 더했을 수 있습니다. 설정을 관리하는 사람에게 확인하세요."}
}

// notJoined is a mismatch where nothing is there that must not be: only the
// app's own tools are not.
func notJoined(what []string) *Problem {
	p := mismatch(talk, what)
	p.Todo = "이 앱이 아직 확인하지 않은 Claude Code 판이거나, 기기의 관리 설정이 앱의 도구를 막았을 수 있습니다. 설정을 관리하는 사람이 있으면 확인하세요."
	return p
}

// unfit is a model that was tried and made reasons up (docs/briefs/3d-asked-reasons.md),
// or one that is not named.
func unfit(model string) *Problem {
	switch {
	case model == "":
		return mismatch(why, []string{"모델의 이름이 없음"})
	case strings.Contains(strings.ToLower(model), "haiku"):
		return &Problem{Code: "model", Message: "이 모델은 근거가 없을 때도 까닭을 지어내어 묻지 않습니다 (" + short(model) + ")"}
	}
	return nil
}

func died(s *session) *Problem {
	p := &Problem{Code: "died", Message: "Claude Code가 끝났습니다.", Todo: "다시 보내면 이어서 묻습니다. 되풀이되면 터미널에서 claude가 실행되는지 확인하세요."}
	if lines := strings.Split(s.err.String(), "\n"); lines[len(lines)-1] != "" {
		p.Message = "Claude Code가 끝났습니다: " + short(lines[len(lines)-1])
	}
	return p
}

// failed turns Claude Code's own report of a failed request into a Problem.
// why is the message with the kind of failure, nil if there was none.
func failed(why *message, result message) *Problem {
	text := result.Result
	if text == "" {
		text = strings.Join(result.Errors, " ")
	}
	text = short(text)
	kind, api := "", ""
	if why != nil {
		kind, api = why.Error, why.APIError
	}
	switch {
	case kind == "authentication_failed" || kind == "oauth_org_not_allowed":
		return &Problem{Code: "login", Message: "Claude Code에 로그인되어 있지 않습니다. (" + text + ")",
			Todo: "터미널에서 claude를 실행해 로그인한 뒤 다시 보내세요."}
	case kind == "rate_limit" || kind == "billing_error":
		return &Problem{Code: "limit", Message: "사용 한도에 닿았습니다. (" + text + ")", Todo: "한도가 풀린 뒤 다시 보내세요."}
	case api == "connection_failed":
		return &Problem{Code: "network", Message: "Anthropic에 연결하지 못했습니다. (" + text + ")", Todo: "네트워크를 확인하고 다시 보내세요."}
	}
	return &Problem{Code: "service", Message: "답을 받지 못했습니다. (" + text + ")", Todo: "잠시 뒤 다시 보내세요."}
}
