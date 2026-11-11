# 내부 Analysis 발행 카드

상태: [Use Case 카드](README.md). HTTP Publish endpoint·public idempotency header를 만들지 않는다.
완료 결과의 독립 검증은 정본의 Compute 계산을 재실행하는 것이 아니라 bytes/schema/identity/actual counts·근거·hash 검증이다.

## AUC-09 — PublishAnalyticsResult

| 항목 | 상세 |
|---|---|
| caller/목적 | Worker가 현재 Run의 단일 bounded payload를 검증·staging한 뒤 Analysis 결과를 일반 발행 |
| Command | RunID·원 job/logical/attempt binding·claim fence·source/input/config/version/result pair·현재 scope proof·고정 검증 stage ref |
| Result | AnalysisPublicationReceipt: Published/Existing/DiscardedStale와 typed result handle·원 hash/disposition receipt. HTTP status 없음 |
| Port | Record current Guard/Revision·Book pointer 참여, Run/verified Stage/PublicationStore·ACK Outbox, TransactionRunner |
| Tx owner | Analysis application의 짧은 실제 Tx. 모든 참여 Adapter가 동일 Tx, nested/독립 commit·Tx 없는 pool fallback 거절 |

1. Worker는 complete input binding/원 Create receipt·현재 attempt/fence를 확인한다. normal Query가 이 동작을 수행하지 않는다.
2. Compute descriptor의 job/Run/attempt/generation·payload/expiry·input/config/version/result pair를 먼저 검사한다.
   stale attempt/삭제 결과는 protocol의 descriptor 검증 후 discard·ACK 경로로 분기할 수 있으며 current 결과로 저장하지 않는다.
3. 현재 V1 SINGLE_RESOURCE media/identity encoding·negotiated bytes/actual size/SHA를 Tx 밖 bounded spool에서 검사한다.
   전송 framing streaming은 chunk/range/pagination wire가 아니다. cap 초과·중단·missing bytes를 부분 성공으로 만들지 않는다.
4. strict schema·정확한 세 Metric/6 section·counts·metricHash·Outcome 충돌·membership/relation/source closure를 검증한다.
   고정 stage를 seal→동일 incarnation의 section/evidence/digest manifest/resultHash 독립 검증→MarkVerified한다.
   수정 가능한 stage·VALIDATED flag·Compute count 선언만으로 발행하지 않는다. 검증 중 외부 Storage/Compute 호출은 DB Tx 밖이다.
5. 최종 Tx는 공통 parent→현재 owner/Guard→필요 logical claim fence→원 Run/attempt/claim·verified stage incarnation·input/config/version/pair/source proof를 비교한다.
   AnalysisResult descriptor·immutable sections/selection index·Run COMPLETED·Dispatch 완료·logical success binding·선택한 Book pointer·PERSISTED ACK Outbox를 함께 commit한다.
   Book pointer는 Record 공개 참여 계약이 소유한다. Analysis SQL이 Record 테이블을 직접 갱신하지 않는다.
6. commit 뒤 같은 ACK identity를 전송한다. 전송 실패는 ACK만 재시도하고 result 재발행/새 Run을 만들지 않는다.

resultId는 Go가 소유하는 typed result handle이며 Compute payloadId·RunID·resultHash와 구분한다.
실제 ID 생성/legacy 수용은 확정한 정책/원 receipt를 따르며 worker retry마다 새 handle을 발급하지 않는다.
Existing은 원 success의 전체 binding을 대조한 경우다. 같은 semantic hash만으로 다른 source/attempt 결과를 성공으로 간주하지 않는다.
commit UNKNOWN은 원 publication identity/fence/영속 receipt로 조정한다. SELECT miss를 rollback 확정으로 보거나 orphan purge·새 ID를 시작하지 않는다.
integrity mismatch는 승인된 safe failure/incident이며 PERSISTED ACK를 보내지 않는다. stale ACK는 Analytics의 attempt/generation 원인을 정확히 고정한다.
404/410은 pinned expiry 전후로 구분하며 409·expiry 전 404를 성공으로 숨기지 않는다. Run COMPLETED와 ACK delivery/expiry 종료는 별도다.

## AUC-10 — PublishPreparedAnalysis

| 항목 | 상세 |
|---|---|
| caller/목적 | Workflow가 비공개 R2/A2의 최종 원자 공개 Tx에서 Analysis 참여 능력을 호출 |
| Command | reprocessing/source-target·A2 Run/attempt/source/input/version/config·현재 scope·private stage incarnation/verified result ref |
| Result | PreparedAnalysisReceipt: 그 Tx에 참여한 result/lineage/pin 변경 사실. commit 성공 증거·public Result가 아님 |
| Tx owner | 상위 Workflow. Analysis는 caller의 실제 Tx 참여 필수·자체 Begin/Commit 없음 |
| 원자 범위 | R2 공개·A2 결과/Run 공개·lineage/현재 pair·Reprocessing 완료·각 모듈 disposition/ACK outbox |

private R2는 일반 published Revision Query/Artifact 준비로 접근하지 않는다. Workflow/attempt/scope/stage-bound prepared source capability가 필요하다.
A2 preparation·result stage는 정상 조회에서 숨기며 input binding/Artifact/grants도 private source 권위에 바인딩한다.
AUC-01의 일반 published source admission과 같은 public route로 private 작업을 생성하지 않는다.
최종 Tx 실패·Record 성공 뒤 Analysis 실패·A2 준비 실패/취소는 R1/A1과 원 latest pair를 유지한다.
R2만 먼저 일반 발행하거나 A2만 public COMPLETED로 노출하지 않는다. private receipt는 commit이 아니다.
VersionSet/lineage/current generation/hash·각 stage incarnation을 검증하고 같은 실제 Tx로 모두 공개한다.
원 commit UNKNOWN을 동일 pair/receipt로 복구하고 각 모듈 ACK는 최종 commit 이후 전송한다.
prepare/custody는 PERSISTED가 아니며 [ADR-073](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md)의
판단 창/새 ACK/TTL은 미채택이다. 무기한 staging·TTL 만으로 삭제 완료를 선언하지 않는다.

## 취소·삭제 capability의 경계

현재 8개 public operation에는 Run cancel이 없다. AP05는 이번 public slice에 endpoint/상태를 추가하지 않고
Record/Workflow의 삭제/재처리 취소를 위한 내부 차단·Compute cancel·실제 정리 checkpoint를 우선 명세하는 방향이다.
browser abort는 취소 Command가 아니다. 명시 취소 intent와 publication은 현재 Guard/원자 CAS로 경쟁하며
발행이 먼저면 정상 결과 유지, 차단이 먼저면 늦은 공개를 막는다. Run 취소 public projection은 Context 후속 조건이다.
Analysis cleanup 상태가 접근 권위가 되지 않으며 Record 삭제 commit 뒤 정상 read/admission/publication은 차단한다.
Raw-only는 Ledger/Analysis 보존, Book 전체 삭제는 모듈별 purge/Artifact/grant/key·실제 부재 checkpoint를 확인한다.
