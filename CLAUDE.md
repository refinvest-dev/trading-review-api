# Claude Code 진입점

@AGENTS.md

## Claude Code 전용 보충

위 `AGENTS.md`가 Codex와 공유하는 단일 정본이다. 규칙·읽기 순서·경계·완료 기준은 `AGENTS.md`와
`docs/`·`engineering/`에만 쓰고 이 파일이나 `.claude/`에 복제하지 않는다. 이 파일은 Claude Code의
도구 차이만 다룬다. 프로젝트 사실·결정은 Codex가 읽지 못하는 auto memory가 아니라 저장소 문서에 기록한다.

### 문서 탐색

- 문서는 3 MB가 넘는다. 전체를 순서대로 읽지 않고 진입점에서 필요한 모듈만 고른다:
  `engineering/IMPLEMENTATION_STATUS.md`(실제 코드·증적) → `engineering/DESIGN_READINESS.md`(결정·잔여 조건)
  → `docs/design/README.md`(업무별 지도) → 해당 설계·검증 기록.
- 여러 engineering 기록을 대조하는 넓은 탐색은 Explore subagent에 맡기고 결론과 근거 경로만 받는다.
- Go 코드·문서·migration·테스트를 읽거나 고치면 `.claude/rules/`의 경로별 읽기 지도가 자동으로 붙는다.
- 제품 정본 `../../context`와 E2E `../../integration`은 `.claude/settings.json`의
  `additionalDirectories`로 읽는다. sibling checkout을 수정하지 않는다.

### 공용 절차(skill)

`.agents/skills/<name>/SKILL.md`가 Codex와 공유하는 절차 정본이고 `.claude/skills/<name>/`은 같은 이름의
얇은 진입점이다. 절차를 바꿀 때는 `.agents/skills/`만 고친다.

- `/verify-change`: CI와 같은 Go 검사·문서 링크 검사를 실행하고 통과/실패/미실행을 구분해 보고한다.
- `/project-status`: 구현 현황·준비도·최근 merge로 현재 진행 상황과 문서 drift를 요약한다.

### Windows 셸

- 문서는 BOM 없는 UTF-8이다. Windows PowerShell 5.1의 `Get-Content`/`Set-Content` 기본값은 한국어를 깨뜨린다.
  읽기·검색은 Read/Grep 도구나 Bash를 쓰고, PowerShell로 쓰면 `-Encoding utf8`을 명시한다.
- `core.autocrlf=true`라 작업 트리는 CRLF, index는 LF다. 줄끝만 바뀐 diff를 만들지 않는다.
- 로컬 Windows의 socket/`-race` 제약과 Linux CI 결과를 구분해 보고한다.
