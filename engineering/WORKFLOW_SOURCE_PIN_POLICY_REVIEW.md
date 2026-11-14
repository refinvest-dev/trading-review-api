# Workflow 정상 legacy source pin 부족 검토 기록

상태: **④ 미채택 후보 연결**, 2026-11-14. Context [PR](https://github.com/refinvest-dev/context/pull/71) `9f63fa8da5171704dc0efb74c18af8a1e6f5199e`를
[Go 연결](../docs/design/workflow-source-pin-policy-review.md)에 고정한다. ①~④ 채택·새 오류/거절 구현·legacy 데이터 조사를 완료한 기록이 아니다.

## 시작 기준과 전파

Context #70·Go #65·Core #135의 병합을 확인했다. 시작 local main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `3a8a7dd5c5f95f2a9d088c8f303d4a2744e29450` |
| trading-review-api | `5146bded06b0be2314d278a8e70a60f020ef8289` |
| core-api | `40357b95e7fb43839fec3b57205e2fce4691c127` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

문서 작성 전 Context main과 local Core의 `verify-context-doc-sync.ps1`는 exit0으로 통과했다.
이는 이번 후보 전파나 전체 contract sync/E2E 결과가 아니다. Core #135의 PR head는 이전 기록 뒤 갱신됐으므로
head `d27e9a04eb6e856cdc9971d0b7a4ad9042496fbf`의 [CI](https://github.com/refinvest-dev/core-api/actions/runs/43602251916/job/132469314931) 성공을 재확인했다. 이전 head CI를 재사용하지 않았다.
이번에 snapshot apply/bytes 비교·PR merge·전체 contract sync·새 E2E는 실행하지 않았다.
Web 포함 E2E 전에는 integration sync `-IncludeWeb`이 선행한다. Context merge 뒤 최신 snapshot/marker·sync를 재확인한다.

## 후보와 Go 판단

| 항목 | 구분 |
|---|---|
| 정상 legacy 부족 | source/type/profile이 표현하지 못하는 필요 pin. 저장 손상·일시 장애·원 receipt UNKNOWN과 별도 |
| 우선안 | 지원 source 제한 + 별도 versioned No-Run 영속 거절. 현재422의 Run 참조 필수 조건은 유지 |
| 요청/실행 | 확인된 request/거절 evidence와 완전한 logical/execution facts를 구분. fake hash·nil Run fallback 금지 |
| 같은 key | 원202/기록실패/No-Run decision을 보존. 복구 뒤 실행은 새 key 정상 admission; No-Run은 retry parent 아님 |
| Go/Tx | typed facts·오류 원인·same actual Tx/source incarnation·Reader/Store·모듈 경계. 새 Aggregate/interface/table 없음 |
| 미결 | variant/code/schema·request comparison evidence·No-Run 수명/삭제·legacy/consumer·운영 수용 |

Source에서 재처리 구현을 못 찾았던 기존 조사와 실제 운영 데이터 부재를 구분한다. source pin/원 receipt를 최신 default로 복원하지 않는다.
원 immutable ID/hash/시각·provenance·현재 Guard/Generation·raw-only/Book 삭제·Tx 밖 I/O 원칙은 유지한다.

## 검사와 미실행

Context 변경 Markdown9개·상대 링크118개·anchor1개·고정 source54개·fence/공백/허용 범위 검사를 통과했다.
기존 Markdown 회귀3개와 Analytics 정적 계약 검사(local links358 resolved)가 성공했다.
Go 변경 Markdown9개·상대 링크356개·anchor7개·고정 source7개, 전체 Markdown199개·상대 링크1291개를 검사했다.
fence/공백/허용 범위와 보호 파일20개 보존도 통과했다.
Context 정확 PR head의 preview·contract2개가 성공했고 dispatch는 skipped였다. Go PR CI는 생성 뒤 별도 확인한다.
Context 후보의 read-only 전파 계획은 시작 Core main 기준 add1/update7, 총8개다. 적용하지 않았다.

보호 파일20개와 사용자 modified/untracked를 보존한다. 전파 계획·정확 PR head CI와 최종 Git은 로컬 `source-pin-policy-*.json`에 기록한다.
helper/evidence는 ignored 산출물로 커밋하지 않으며 old mutation helper를 재실행하지 않는다.
새 source 분류/No-Run 거절·receipt 저장/수명·semantic assertion·SQL/DDL/EXPLAIN·실제 경합/UNKNOWN·HTTP/JWT/authority·
Member 선형화·Worker/Compute/private·ACK/실제 부재·DB/ID/단일 writer/backup·새 E2E와 WR-DRAFT-01~14는 미실행이다.
기존 문서/정적/기술 Tx CI를 새 계약 수용으로 보고하지 않는다. 후속은 ①~④ 통합 결정표와 필요한 versioned 계약/consumer 전파 계획이다.
agent는 main push·merge·force-push를 하지 않는다.
