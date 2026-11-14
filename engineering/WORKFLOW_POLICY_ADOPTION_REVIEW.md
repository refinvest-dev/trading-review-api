# Workflow 채택 정책 반영 검토 기록

상태: **①~④ 동작 원칙 채택 반영**, 2026-11-15. Context [PR](https://github.com/refinvest-dev/context/pull/73) `553591031331e253e063e6bef6f6a1bd5d8823b8`의
[채택 정책](https://github.com/refinvest-dev/context/blob/553591031331e253e063e6bef6f6a1bd5d8823b8/docs/TRADING_REVIEW_REPROCESSING_POLICY.md)·[ADR-080](https://github.com/refinvest-dev/context/blob/553591031331e253e063e6bef6f6a1bd5d8823b8/docs/DECISIONS.md#adr-080--trading-review-reprocessing-policy-adoption)을
[Go 설계](../docs/design/workflow-policy-decisions.md)에 연결했다. 사용자의 명시 채택 승인을 근거로 하며 문서 merge/CI를 승인으로 추정한 것이 아니다.

## 시작 기준

Context #72·Go #67·Core #137 병합을 확인했다. 시작 local main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `41cd77633fca993a44606c39b702ca7aca224018` |
| trading-review-api | `7f0f29d618ce3fc63c819aad4bfc22e7be25f30b` |
| core-api | `cf809262e8dfa5a5b7ab871b9310128d782659e4` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

문서 작성 전 main 기준 Core `verify-context-doc-sync.ps1`는 exit0이었다.
Core #137 head `74f4058549b2cc75e6451f401aef18181df79d5b`의 CI 성공을 확인했다.
이번 채택 문서 전파·snapshot bytes 비교/apply·merge·전체 contract sync·새 E2E는 미실행이다.
Web 포함 E2E 전에는 integration sync `-IncludeWeb`이 선행한다.

## 채택/미결과 확정 시점

| 구분 | 반영 |
|---|---|
| 채택 | 신규 owner/hash·request intent/facts/실행 비교·reason/FAILED 수렴·원 admission/요청별 audit·versioned422/Run 없는 영속 거절의 원칙 |
| 구현 전 문서 확정 | exact variant/code·req/res·원 request/receipt 비교·수명/삭제/key 재사용·profile/지원 source/legacy·의미/Tx·오류/복구 경계 |
| 상세 설계/구현 검증 | 물리 model/SQL/제약·Port 능력·내부 struct/함수/파일. 의미/원자성은 선행 설계, SQL/경합/부하로 조정 |
| 이번 승인 밖 | ADR-079 전체·다른 DRAFT·미결schema/code/TTL수치·기존bytes rewrite·업무 구현/활성화·운영 인계 |

개별 리뷰의 과거 미채택 표기보다 현재 ADR-080 범위를 우선한다. 이미 채택한 원칙에 재승인을 요구하지 않는다.
기존 OpenAPI/hash 식/vector·Compute·SQL/runtime은 수정하지 않았다. 아직 실제 No-Run 응답/Store/Worker/마이그레이션을 구현하지 않았다.

## 검사와 미실행

Context 변경 Markdown16개·상대 링크154개·anchor4개·고정 source64개·fence/공백/허용 범위 검사를 통과했다.
기존 Markdown 회귀3개와 Analytics 정적 계약 검사(local links374 resolved)가 성공했다.
Go 변경 Markdown12개·상대 링크396개·anchor7개·고정 source12개, 전체 Markdown202개·상대 링크1313개를 검사했다.
fence/공백/허용 범위와 보호 파일20개 보존도 통과했다.
Context 정확 PR head의 preview·contract2개가 성공했고 dispatch는 skipped였다. Go PR CI는 생성 후 별도 확인한다.
Context 후보의 read-only 전파 계획은 Core `cf809262e8dfa5a5b7ab871b9310128d782659e4` 기준 add1/update14, 총15개다. 적용하지 않았다.

사용자 modified/untracked·환경 파일20개 hash를 보존한다. 로컬 `policy-adoption-*.json`/helper/evidence는 ignored이며 커밋하지 않는다.
새 schema/vector·legacy inventory/consumer byte 일치·원 request/receipt/No-Run semantic assertion·SQL/경합/UNKNOWN·
HTTP/JWT/Member/commit 선형화·Worker/Compute/private/ACK/실제 부재·DB/ID/단일 writer/backup·새 E2E 및 WR-DRAFT-01~14는 미실행이다.
기존 문서·정적·기술 Tx CI는 채택한 정책의 실제 수용을 증명하지 않는다. 후속은 미결 외부/보관 계약을 구현 전 문서 설계로 확정하는 작업이다.
agent는 main push·merge·force-push를 하지 않는다.
