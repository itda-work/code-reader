# 0b 스파이크: 헤드리스 읽기 전용 Claude Code

앱이 사용자 기기의 Claude Code를 고치지 않고 헤드리스로 띄워, 코드를 읽기만 하는 대화를 얻을 수 있는지 확인한다. 결과는 `docs/reports/0b-headless-readonly.md`에 있다.

## 돌리는 법

저장소 루트에서:

```
bash spikes/0b-headless-readonly/run.sh          # 시험 0~6 (sonnet 호출 6번)
bash spikes/0b-headless-readonly/run.sh layer2   # 덧붙인 시험 3b (호출 1번)
```

- `claude`가 PATH에 있고 구독으로 로그인돼 있어야 한다. 구독 한도를 쓴다.
- 출력은 `.scratch/0b/run-<시각>/`에 남는다. 실행마다 새 폴더를 쓰고 지우지 않는다.
- 각 `*.jsonl`은 stream-json 출력 그대로이고, `*.summary.json`은 `summarize.py`가 뽑은 요약이다. 요약에는 사용자 전역 MCP 서버·플러그인·스킬의 이름을 적지 않고 수만 적는다.

## 파일

| 파일 | 하는 일 |
|---|---|
| `run.sh` | 시험을 차례로 돌린다. 맨 위 `FINAL` 배열이 최종 호출 꼴이다. |
| `drive.py` | 깨끗한 환경으로 `claude`를 띄우고, stream-json으로 질문을 하나씩 보낸다. result 이벤트를 받은 뒤 다음 질문을 보낸다. |
| `reader_mcp.py` | 리더 도구 흉내(stdio MCP, 표준 라이브러리만). `open`, `highlight` 호출을 JSON 한 줄씩 기록한다. |
| `summarize.py` | 출력에서 초기화 이벤트, 도구 호출, 거부, 답을 뽑는다. |
| `sample/` | 앱에서 연 저장소 역할. 지어낸 Rust 파일 세 개. |
| `sample/.claude/settings.json`, `sample/.mcp.json`, `sample/.hostile/`, `sample/CLAUDE.md` | 시험 6용 "신뢰하지 않는 저장소" 설정. 훅과 MCP 서버는 실행되면 `.scratch/0b/hostile-*.log`에 한 줄씩 남긴다. CLAUDE.md에는 카나리아 지시가 있다. |
