# Workflow receipt 수명 확정 검토 기록

상태: **ADR-081 수명/삭제/key 차단 확정 반영**, 2026-11-15. Context [PR](https://github.com/refinvest-dev/context/pull/75) `13f6093eae21b245b0f6e8a4563c6652930cdff4`의
[정본](https://github.com/refinvest-dev/context/blob/13f6093eae21b245b0f6e8a4563c6652930cdff4/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)·[ADR-081](https://github.com/refinvest-dev/context/blob/13f6093eae21b245b0f6e8a4563c6652930cdff4/docs/DECISIONS.md#adr-081--trading-review-reprocessing-receipt-retention)을
[Go admission](../docs/design/workflow-admission-contract.md)에 연결한다. 사용자의 명시 승인이며 선택 대기가 아니다.

## 기준과 전파

Context #74·Go #69 병합을 확인했다. 시작 local main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `a09c9180f4dec1cdc80d8a06c16a674b10d3b248` |
| trading-review-api | `f79bbeb05606605739487c1c49b382802aff460f` |
| core-api | `c5827ea0174ef0ce265283bd323209caa0dc140f` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

작성 전 main 기준 Core docs sync는 exit1 불일치였다. 선행 Core #139의 head `fd3f7b9c3280e5300f87de4d07b61cb9dab0c140`에서
[CI](https://github.com/refinvest-dev/core-api/actions/runs/43616720776/job/132513282004) 성공·미병합을 확인했다. snapshot bytes 비교/apply·merge는 하지 않았다.
최신 후보 snapshot 전파·전체 contract sync·새 E2E는 별도다. Web 포함 E2E 전 integration sync `-IncludeWeb`이 선행한다.

## 확정과 구현 경계

| 범위 | 반영 |
|---|---|
| 최소 원장 | Book 수명, 관련 source/상위 명시 삭제 우선. lossless request 비교·원 decision/필수 근거/audit 보존 |
| 추가 진단 | 최초 영속 decision+P30D, replay/조회 비연장. 필수 원장 자료를 진단으로 분류해 지우지 않음 |
| 최소 차단 | 삭제 control 완료/복구+P180D. 미완료/FAILED는 완료/복구 전 만료 금지. 원 receipt 재현/금융 payload 보관용 아님 |
| key/삭제 | owner+operation namespace 유지·유효 retired key의 다른 Book 재사용 차단. purge와 예약 전환 사이 공백 없음 |
| 실제 구현 | 물리 model/보안·최소 key 표현·부모 row purge 후 lookup·CAS/lock·bounded cleanup/실제 부재·backup restore 수용은 별도 |

수명 선택에 재승인을 요구하지 않는다. 과거 DRAFT/검토 기록의 대기 문구보다 ADR-081이 우선한다.
기존 No-Run422 4필드·원 key/ID/hash·현재 Guard·Raw-only/Book 삭제·same actual Tx/UNKNOWN 원 fence는 유지한다.
공개 endpoint/응답 field·OpenAPI·hash/vector·SQL/TTL/cleanup·Go 업무 코드/Worker는 변경하지 않았다.

## 검사와 미실행

Context 변경 Markdown14개·상대 링크186개·anchor5개·고정 source24개·fence/공백/허용 범위 검사를 통과했다.
기존 Markdown 회귀3개·Analytics 정적401링크를 통과했다. Go 변경 Markdown8개·상대 링크375개·anchor7개·고정 source11개, 전체 Markdown205개·상대 링크1340개를 검사했다.
fence/공백/허용 범위·보호 파일20개 보존도 통과했다.
Context 정확 PR head의 preview·contract2개가 성공했고 dispatch는 skipped였다. Go PR CI는 생성 후 별도 확인한다.
Context 정본의 read-only 전파 계획은 Core `c5827ea0174ef0ce265283bd323209caa0dc140f` 기준 add3/update12, 총15개다. 앞선 미전파도 포함하며 적용하지 않았다.

사용자 modified/untracked·환경 파일20개 hash를 보존한다. `receipt-retention-*.json`과 helper/evidence는 ignored이며 커밋하지 않는다.
기존 No-Run schema/정적 checker는 미변경이므로 이번 local 실행에서 재검사하지 않았다. 과거154/275/29 결과를 새 수명 의미의 실행 증거로 보고하지 않는다.
새 수명/삭제·key 전환·경합/UNKNOWN·Member/commit·HTTP/client·Worker/Compute/private/실제 부재·DB/ID/단일 writer/backup·새 E2E 및 WR-DRAFT-01~14 semantic assertions는 미실행이다.
다음은 최소 자료/보안·전환/clock/CAS·consumer·저장 계약/실제 수용 계획을 구현 전 구체화하는 단계다. 업무 구현/활성화는 명시 범위에 따른다.
agent는 main push·merge·force-push를 하지 않는다.
