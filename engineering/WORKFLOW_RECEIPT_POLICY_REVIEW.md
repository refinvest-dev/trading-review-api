# Workflow 원 admission receipt 검토 기록

상태: **③ 미채택 후보 연결**, 2026-11-14. Context [PR](https://github.com/refinvest-dev/context/pull/70) `79903877a99a4c9c35f8136098fecb9b2431270f`를
[Go 연결](../docs/design/workflow-receipt-policy-review.md)에 고정한다. ①~③ 정책 채택·업무 구현을 완료한 기록이 아니다.

## 조사 기준

Context #69·Go #64·Core #134의 병합을 확인했다. 아래 시작 local main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `52ed51f3750a40a944ff0712cb5763560b65293c` |
| trading-review-api | `9297db848507b1b45e9e0b5bdddfaf7fc66b0028` |
| core-api | `ab7402577a32758b8d600e3dbfd5cd54b6fcce3c` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

문서 작성 **전** Context main 기준 `verify-context-doc-sync.ps1`는 local Core snapshot 불일치로 exit1이었다.
이후 후보 worktree를 기준으로 다시 실행한 결과나 최신 snapshot 적용 완료와 혼동하지 않는다.
선행 [Core #135](https://github.com/refinvest-dev/core-api/pull/135)의 head `fc0d8bd3c308e397c822d199e933e53895f5a5e3`에서
[CI](https://github.com/refinvest-dev/core-api/actions/runs/43600639610/job/132464414055) 성공·미병합을 확인했다. 이는 snapshot bytes 비교나 전체 sync 성공 증거가 아니다.
이번에 snapshot bytes 비교/apply·PR merge·전체 contract sync·새 E2E는 실행하지 않았다.
Web 포함 E2E 전에는 integration sync `-IncludeWeb`이 선행해야 한다.

## 제품 후보와 Go 경계

| 항목 | 검토 결과 |
|---|---|
| 원 admission/현재 상태 | 원202 뒤FAILED와 기록410/422를 구분. 원 profile·decision evidence로 재현하며 현재 Guard 우선 |
| key별 이력 | 같은 Run 수렴에도 각 request binding/reason/시각·receipt 구분. 원 Run.reason·부모 key mapping 보존 |
| 실패 수렴 | 원 FAILED의 검증된 최초 종류 계승은 미채택 권장. state만으로 원 오류/202를 추정하지 않음 |
| Tx/Go Result | commit 확인 전 임시 outcome을 응답하지 않음. 실제 저장 error와 durable rejection을 구분; NULL/저장 손상을 ID0/409로 숨기지 않음 |
| Reader/recovery | 순수 조회와 command fence/effect 조정 분리. post-commit projection 실패/HTTP abort가 원 admission을 취소하지 않음 |
| 수명 | 최소24h/longer logical mapping·삭제·legacy evidence 구분. 새 TTL/무기한 body·No-Run/새422는 채택하지 않음 |

고정 Core Store/V1 DDL은 nullable resource_id·fingerprint를 저장한다. 재처리 전체 receipt가 구현됐거나 실제 불완전 row가 존재한다는 증거가 아니다.
원 이력이 없는 범위와 불명인 범위를 나누고 default/최신 값으로 receipt/pin을 backfill하지 않는다.

## 실제 검사와 미실행

Context 변경 Markdown9개·상대 링크118개·anchor2개·고정 source31개·fence/공백/허용 범위 검사를 통과했다.
기존 Markdown 회귀3개와 Analytics 정적 계약 검사(local links349 resolved)가 성공했다.
Go 변경 Markdown9개·상대 링크345개·anchor7개·고정 source8개, 전체 Markdown197개·상대 링크1274개를 검사했다.
fence/공백/허용 범위와 보호 파일20개 보존도 통과했다. 초기 로컬 검사 helper의 중복된 경로 오기를 수정한 후 이 결과를 확인했다.
Context 정확 PR head의 preview·contract2개가 성공했고 dispatch는 skipped였다. Go PR CI는 생성 뒤 별도 확인한다.
Context 후보의 read-only 전파 계획은 시작 Core main 기준 add2/update8, 총10개다. 앞선 미전파 변경도 포함하며 적용하지 않았다.

전파 계획·정확 PR head CI·보호 파일 hash는 로컬 `receipt-policy-*.json`으로 기록한다. local helper/evidence는 ignored이며 커밋하지 않는다.
새 receipt semantic assertion·cross-key audit 저장·SQL/DDL/EXPLAIN·경합/commit UNKNOWN·HTTP/JWT/authority·Member 선형화·
Worker/private child·Compute/ACK/수명/Analytics 실제 부재·DB/ID/단일 writer/backup·새 E2E와 WR-DRAFT-01~14는 미실행이다.
문서/schema·기술 Tx CI 성공을 새 의미 수용으로 보고하지 않는다. 다음은 정확 채택 범위 확인과 ④ 불명 source pin 논의다.
agent는 main push·merge·force-push를 하지 않는다.
