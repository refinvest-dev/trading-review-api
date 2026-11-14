# Workflow admission 상세 계약 검토 기록

상태: **ADR-080 후속 wire/비교 설계**, 2026-11-15. Context [PR](https://github.com/refinvest-dev/context/pull/74) `7947e025abd41cb28f6e34d0632d3e6f7297b326`를
[Go 연결](../docs/design/workflow-admission-contract.md)에 고정한다. 원칙은 채택됐고 새 wire/수명/업무 runtime 수용은 별도다.

## 기준과 선행 전파

Context #73·Go #68·Core #138 병합을 확인했다. 시작 main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `21ac058fecd7ee358c231e829b901958a8e3211a` |
| trading-review-api | `bc4ba5c3961c49d7dacb7aebebf358b96b4c2fda` |
| core-api | `cf809262e8dfa5a5b7ab871b9310128d782659e4` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

Core checkout은 작업 중 #138 merge commit `c5827ea0174ef0ce265283bd323209caa0dc140f`로 외부 갱신됐다.
clean main/remote main/merge 일치·시작 HEAD의 후속을 읽기 전용 확인했다. agent가 Core checkout을 수정/갱신하지 않았다.
해당 Core head와 문서 작성 전 Context main 기준 docs sync는 exit0이었다. 이전 inspection Core와 기준을 구분한다.
Core #138 head `ad2b092e3263e9759ffddfc0b91ceca67cc06ddc` CI success를 확인했다.
이번 후보 snapshot bytes 비교/apply·merge·전체 contract sync·새 E2E는 미실행이다. Web 포함 E2E 전 sync `-IncludeWeb`이 선행한다.

## 설계·선택 경계

| 항목 | 결과 |
|---|---|
| descriptor/facts | 원 intent/profile/default와 검증 pin·정상 부족 근거·decision을 구분. No-Run 자료를 실행 binding으로 승격하지 않음 |
| No-Run422 | UnpinnedSourceRejectionV2Draft·REPROCESSING_SOURCE_PIN_UNAVAILABLE·필수4필드/no Run·receipt/details. admit422에만 허용 |
| 기존 RecordedFailure | code별 Run 참조 필수 유지. branch/code 구분이며 generic error/다른 status를 완화하지 않음 |
| 원 decision/오류 | current Guard·원 request/receipt·UNKNOWN/현재 trace·같은 Tx/commit 확인. technical/손상을 No-Run으로 변환하지 않음 |
| 수명 | 상세30일+최소 Book 매핑 권장 질문은 선택 대기. source/Book/Member 삭제/backup·key 재사용/최소 자료는 gate |

active OpenAPI·논리 hash/vector·Compute·Go business source/SQL·migration은 변경하지 않았다. 기존 DRAFT YAML2개와 정적 checker를 구체화했다.
No-Run schema/예제는 synthetic이며 실제 source/DB dataset·commit/current authority·운영 지원을 증명하지 않는다.

## 검사와 미실행

Context 변경 파일13개(Markdown10개)·상대 링크134개·anchor2개·고정 source27개·fence/공백/허용 범위를 검사했다.
기존 Markdown 회귀3개·Analytics 정적388링크를 통과했다.
Reprocessing static: 8 operations·154 schema 예제 검증·275 schema 사례·29 거절 변이 통과. 캐시 적용 전/후 같은 결과다.
Go 변경 Markdown8개·상대 링크365개·anchor7개·고정 source7개, 전체 Markdown204개·상대 링크1329개를 검사했다.
fence/공백/허용 범위·Python 구문·보호 파일20개 보존도 통과했다.
Context 정확 PR head의 preview·contract2개가 성공했고 dispatch는 skipped였다. Go PR CI는 생성 후 별도 확인한다.
Context 후보의 read-only 전파 계획은 현재 Core `c5827ea0174ef0ce265283bd323209caa0dc140f` 기준 add2/update9, 총11개다. 초기 inspection Core와 기준을 구분하며 적용하지 않았다.

사용자 modified/untracked·환경 파일20개를 보존한다. `admission-contract-*.json`/helper는 ignored 로컬 증적으로 커밋하지 않는다.
새 source 분류·원 request/receipt·수명/삭제·actual authority/Member-commit·SQL/경합/UNKNOWN·HTTP/client decoder·Worker/Compute/private/ACK/실제 부재·
DB/ID/단일 writer/backup·새 E2E 및 WR-DRAFT-01~14 semantic assertions는 미실행이다. 정적 schema/Go 기술 CI와 구분한다.
후속은 수명 선택·정확 descriptor/retention·legacy/consumer·실제 수용/전파 조건 정합이며 명시 범위 전 업무 구현을 시작하지 않는다.
agent는 main push·merge·force-push를 하지 않는다.
