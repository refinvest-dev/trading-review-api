# Workflow 순차 정책 통합 결정표 검토 기록

상태: **①~④ 통합 권고 연결·미채택**, 2026-11-14. Context [PR](https://github.com/refinvest-dev/context/pull/72) `bceee683a3546607c074d7584b014f47c8d18dc8`를
[Go 연결](../docs/design/workflow-policy-decisions.md)에 고정한다. 실제 정책 채택·활성화/업무 구현·수용을 완료한 기록이 아니다.

## 시작 기준과 외부 갱신

Context #71·Go #66의 병합을 확인했다. 시작 local main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `4686b2f1efc9ffdcf6cebaad8b7d357ca730df4a` |
| trading-review-api | `0c60348bfd4ebce6496fc368514b5dfff2aea682` |
| core-api | `40357b95e7fb43839fec3b57205e2fce4691c127` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

문서 작성 전 main 기준 Core `verify-context-doc-sync.ps1`는 exit1 불일치였다.
작업 도중 Core #136이 병합되고 local Core가 `2e1c014934168b70c631ed1c56c827c766791674`로 외부 갱신됐다.
clean main/remote main/#136 merge 일치·시작 HEAD의 후속임을 읽기 전용 확인했다. agent가 Core checkout을 갱신/수정하지 않았다.
그 후 최신 Core로 문서 sync를 다시 실행하지 않았으며 시작 실패를 현재 main 실패/성공으로 바꿔 보고하지 않는다.
Core #136 head `96e7f5ade994ffe828c9655ea4e0f8f5d8cc0c81`의 [CI](https://github.com/refinvest-dev/core-api/actions/runs/43604124782/job/132474973414) 성공을 확인했다. 전파 계획은 갱신된 Core 기준으로 별도 기록한다. snapshot bytes 비교/apply·merge·전체 contract sync·새 E2E는 미실행이다.
Web 포함 E2E 전에는 integration sync `-IncludeWeb`이 선행한다.

## 통합 판단

| 범위 | 권고/검토 |
|---|---|
| 설계 채택 권고 | Member owner/업무 field·구분된 비교·원 admission/요청별 audit·원인 분류. 실제 채택 표시 아님 |
| 조건부 | 신규 bytes/legacy 적용·reason 차이 수렴·FAILED 원 admission 계승·지원 source와 No-Run variant |
| 보완 | 원 request intent와 확인된 facts를 구분해 No-Run에 완전 실행 pin/logical key를 요구하지 않음 |
| 보류 | exact variant/code·No-Run 수명/삭제/consumer·물리 model·실제 운영 수용·업무 구현 전환 |
| Go | 작은 소비자 능력·구분된 facts/Result·동일 Tx/현재 Guard·Reader/Store·오류 원인·Context 수명. 새 interface/부모/table 생성 없음 |

개별 후보의 오래된 후속 안내보다 통합 표를 먼저 읽도록 연결하고 반복 agent 안내를 줄였다.
기존 canonical wire/hash/vector·active/draft YAML·검사기·Compute·SQL/runtime은 수정하지 않았다. 제품 문서 복제 관리 체계를 integration에 도입하지 않는다.

## 실제 검사와 미실행

Context 변경 Markdown10개·상대 링크108개·anchor1개·고정 source53개·fence/공백/허용 범위 검사를 통과했다.
기존 Markdown 회귀3개와 Analytics 정적 계약 검사(local links361 resolved)가 성공했다.
Go 변경 Markdown8개·상대 링크362개·anchor7개·고정 source4개, 전체 Markdown201개·상대 링크1301개를 검사했다.
fence/공백/허용 범위와 보호 파일20개 보존도 통과했다.
Context 정확 PR head의 preview·contract2개가 성공했고 dispatch는 skipped였다. Go PR CI는 생성 뒤 별도 확인한다.
Context 후보의 read-only 전파 계획은 갱신된 local Core `2e1c014934168b70c631ed1c56c827c766791674` 기준 add1/update8, 총9개다. 시작 Core `40357b95e7fb43839fec3b57205e2fce4691c127`와 기준을 구분하며 적용하지 않았다.
후속 검사는2026-11-15에도 이어졌으며 로컬 증적의 시각/정확 head를 따른다.

보호 파일20개와 사용자 modified/untracked를 보존한다. local helper/evidence는 ignored이며 `policy-matrix-*.json`에 기록한다.
새 request 비교/No-Run·receipt 수명/실패 수렴 semantic assertion·legacy inventory/vector·SQL/DDL/경합/UNKNOWN·HTTP/JWT/authority·
Member/commit 선형화·Worker/Compute/private/ACK/실제 부재·DB/ID/단일 writer/backup·새 E2E와 WR-DRAFT-01~14는 미실행이다.
기존 문서/정적/기술 Tx CI를 새 정책 수용으로 보고하지 않는다. 다음은 실제 결정 범위 기록과 조건부 계약/consumer·수명/운영 수용 계획이다.
agent는 main push·merge·force-push를 하지 않는다.
