# Workflow request/execution binding 검토 기록

상태: **① 범위 보완·② 미채택 후보 연결**, 2026-11-14. Context [PR](https://github.com/refinvest-dev/context/pull/69) `e5267d1512ba24484d8e48763553cd445422e3ce`를
[Go 연결](../docs/design/workflow-binding-policy-review.md)에 고정했다. 정책 채택·업무 구현·schema/hash/vector 변경은 아니다.

## 시작 기준과 선행 전파

Context #68·Go #63·Core #133의 병합을 확인했다. 시작 local main은 조회한 remote main과 일치했다.

| 저장소 | 시작 SHA |
|---|---|
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| context | `4b2ac85dbb24aeb783aab2b1abf9af0300dd7c8a` |
| trading-review-api | `09a39c87c8f9a5f562c2a4129c828b8e51ac069d` |
| core-api | `f9e20e48d5e350dfbba7021ee1d08c6142dd68e0` |
| compute-api | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

[Core #134](https://github.com/refinvest-dev/core-api/pull/134)은 head `621bebda45c34c6802a73f664d5bd2f174a1b3d0`에서
[CI](https://github.com/refinvest-dev/core-api/actions/runs/43598128356/job/132456904557) 성공·미병합이었다.
이는 snapshot 파일 bytes를 이번에 비교하거나 최신 main sync가 성공한 증거는 아니다.
현재 후보 Context worktree와 시작 Core main의 `verify-context-doc-sync.ps1`는 불일치로 exit1이었다.
후보 문서와 앞선 미전파 변경을 포함한 검사이며, 시작 Context main만 별도 checkout해 검사한 결과가 아니다.
snapshot apply/merge·전체 contract sync·새 E2E는 실행하지 않았다. Web 포함 E2E 전에는 integration sync `-IncludeWeb`이 선행한다.

## 이번 판단

| 항목 | 구분 |
|---|---|
| ① Config/legacy 보완 | 적용 Config는 resolved hash, 재처리 key 이력 없음 확인 시 불필요한 alias 없음. 기존 Compute/Revision hash는 보존 |
| request binding | 같은 key의 원 source/pin·의도·reason/parent/profile 의미 비교 |
| execution binding | 다른 key의 exact source/target/config/outputs/publish·실행 정책 동등성 |
| reason/parent | 요청/audit에 보존. 실행 equality와 별개로 reason 권한·FAILED parent/chain/effect/successor 필수 검증 권장 |
| Go | typed facts·목적별 비교·작은 소비자 능력·동일 Tx·오류 원인 구분. 미사용 공통 타입/interface·새 digest 없음 |

상위 'full binding'을 모든 필드의 일괄 동일 비교로 구현하지 않도록 연결했다. reason 차이 수렴/audit·retry chain·profile 동등성은 미채택이다.
①/② 채택·③ 원 receipt·④ source pin·ADR-073/AP/LP/운영 인계·업무 구현 범위를 승인하지 않는다.

## 검사와 미실행

Context 변경 Markdown9개·상대 링크105개·anchor1개·고정 source27개·fence/공백/허용 범위 검사를 통과했다.
기존 Markdown 회귀3개와 Analytics 정적 계약 검사(local links341 resolved)가 성공했다.
Go 변경 Markdown8개·상대 링크334개·anchor7개·고정 source6개, 전체 Markdown195개·상대 링크1256개를 검사했다.
fence/공백/허용 범위와 보호 파일20개 보존도 통과했다.
Context 후보 head의 read-only 전파 계획은 시작 Core main 기준 add2/update6, 총8개로 앞선 미전파 변경도 포함하며 적용하지 않았다.
Context 정확 PR head의 preview·contract2개는 성공했고 dispatch는 skipped였다. Go PR head CI는 생성 후 별도 확인한다.

문서/정적 검사 성공을 새 binding 의미 테스트나 hash oracle로 해석하지 않는다. 보호 파일20개와 사용자 modified/untracked를 보존한다.
전파 계획·Context/Go 정확 PR head CI는 로컬 `binding-policy-*.json`으로 기록한다. ignored helper/evidence는 커밋하지 않는다.

새 field/schema·binding digest/vector·SQL/DDL/EXPLAIN·실제 경합/UNKNOWN·reason audit 저장·retry chain 실행·HTTP/JWT/authority·
Member/commit 선형화·Compute child/private·ACK/수명/Analytics actual absence·DB/ID/단일 writer/backup·새 업무 E2E와
WR-DRAFT-01~14 semantic assertions는 미실행이다. 기존 기술/Tx·schema CI와 구분한다.
다음은 정확 채택 범위 확인과 ③ 원 admission receipt 논의다. main push·merge·force-push는 하지 않는다.
