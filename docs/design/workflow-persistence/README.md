# Workflow 저장 소비자 Port·SQL·통합 검토

상태: **구현 전 상세 계약 후보**. 실제 Go interface/package·migration·SQL 실행·제품 후보 채택이 아니다.
[삭제 저장](../workflow-deletion-storage/README.md)·[재처리 저장](../workflow-reprocessing-storage/README.md)의 능력을
소비자 메서드/receipt·오류·CAS·제약 후보로 연결한다. [통합 판정](../workflow-decisions.md)과 [기록](../../../engineering/WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md)을 함께 읽는다.

## 읽는 순서와 능력 목록

| 문서 | 범위 |
|---|---|
| [조회·접수](queries-and-admission.md) | P01~05/P10~12·Reader/Store·request/logical fence·durable rejection/retry |
| [삭제 실행·control](deletion-execution-and-control.md) | P06~09·claim/plan/checkpoint·late identity·완료/remediation |
| [child·최종 공개](child-and-publication.md) | P13~19·prepared source·단일 Tx·취소/실패·기존 ACK/cleanup 재사용 |
| [SQL·graph·수용](sql-locks-and-acceptance.md) | candidate SQL/제약·전체 writer 상대 순서·source 10건·기존 계획 연결 |

| ID | 실제 소비자/능력 | 메서드 후보 |
|---|---|---|
| WFP-P01 | 삭제 상태 Query·DeletionReader | GetByID |
| WFP-P02 | Record 내부 command Store | LoadDeletionByID, LoadReprocessingByID, 제한된 Update |
| WFP-P03 | public request 직렬화/의미 | AcquireRequestFence, CompareRequestClaim, CompleteRequestClaim |
| WFP-P04 | Record/Analysis 삭제 inventory | CaptureScopeInventory, ReadClosurePage, BindClosureBatch |
| WFP-P05 | 삭제 접수 참여 | AdmitDeletion |
| WFP-P06 | 소유 모듈별 실행 선점 | ClaimNext, RenewClaim, ReleaseClaim |
| WFP-P07 | 삭제 계획/원 effect 보완 | PrepareDeletionWork, RecordLateEffectIdentity |
| WFP-P08 | 삭제 checkpoint/진행/decision | RecordAbsenceAndAdvance, CompleteDeletion, FailDeletion |
| WFP-P09 | 원 FAILED의 새 복구 요청 | RemediateDeletion |
| WFP-P10 | 재처리 상태/목록 Query | GetByID, ListByBookID |
| WFP-P11 | 재처리 접수 참여 | AdmitReprocessing |
| WFP-P12 | 재처리 logical 관계/명시 retry | CompareLogicalBinding, AdmitExplicitRetry |
| WFP-P13 | Record child intent/준비 | BindRecordChild, RecordPreparedRevision |
| WFP-P14 | 제한된 Record private source | CheckPreparedSource, ReadPreparedSourcePage, PrepareExportIntent |
| WFP-P15 | Analysis private child 접수 | AdmitPreparedAnalysis, 기존 BindInputOnce/Stage 능력 |
| WFP-P16 | parent 단계 checkpoint | ObservePreparedChild, ScheduleNext |
| WFP-P17 | Workflow 최종 공개 조율 | PublishReprocessing: Record/Analysis 공개 참여 능력 조합 |
| WFP-P18 | 취소/실패 원자 decision | CancelReprocessing, FinishReprocessingFailure |
| WFP-P19 | 모듈별 ACK/cleanup control | 기존 IPC/APC ACK·resource reservation/absence 메서드 재사용 |

19개는 추적용 능력 ID다. 19개 interface/table/package 또는 거대한 WorkflowRepository/UoW를 만들라는 지시가 아니다.
Workflow는 공개 business capability·불변 DTO만 소비하며 P02 Root Store는 각 모듈 내부 Application에만 제공한다.
Record는 Analysis를 import하지 않는다. Workflow가 두 capability의 같은 Tx 사실을 검증/매핑하며 모듈은 자기 SQL만 실행한다.
같은 계약은 직접 주입하고 실제 subset은 작은 소비자 interface/함수로 좁힌다. 아직 소비자 없는 빈 package/ByName/SaveAll은 만들지 않는다.

## Go 반환·오류·수명

| 상황 | 반환/처리 |
|---|---|
| 단건 View/Root | 유효 값 또는 typed 의미 오류. nil/zero 성공·DB 장애의 not-found 축소 금지 |
| due queue 없음 | `(claim, false, nil)` 허용. 빈 queue는 scope/resource absence가 아님 |
| 저장 성공 | exact identity/pin·newVersion/decision의 작은 receipt. callback 안에서는 provisional |
| 기존 effect/decision | full binding이 맞는 Existing receipt. 원 count/결과/의도 변경 없음 |
| 조건부 저장 0건 | LeaseLost/ConditionChanged·부재/차단/identity 손상을 증거대로 분류. 무조건 conflict/성공 아님 |
| 부분 DML 뒤 오류 | callback까지 error 전파·전체 rollback. bool false를 정상 완료로 삼키지 않음 |
| commit UNKNOWN | 안전한 outcome 오류와 원 fence/영속 receipt로 복구. 즉시 retry/실패 decision이 아님 |

LeaseLost/ConditionChanged/IdentityConflict/CorruptStoredState 등은 소비자 의미 후보이며 공통 HTTP enum이 아니다.
New 입력 오류·Restore 저장 손상·Port 오류·inbound safe response를 분리한다. raw SQL/인자/SDK 원인을 public Wrap/Join/Unwrap chain에 붙이지 않는다.
Expected/Claim struct를 caller가 만들었다는 사실은 권한이 아니다. bound capability가 같은 Tx의 현재 owner/Guard·DB identity/epoch/version을 검증한다.
slice/map/bytes·Snapshot/getter는 필요한 깊이로 복사하고 typed nil/alias·실패 Root 재사용을 피한다.

```go
// 설명용 모듈 내부 port 단편. import/ID/VO/receipt는 생략했으며 production 선언/compile 증거가 아니다.
type DeletionLoader interface {
    LoadDeletionByID(context.Context, OwnerID, DeletionRequestID) (*DeletionRequest, error)
}
type DueDeletionClaimer interface {
    ClaimNext(context.Context, DeletionClaimQuery) (DeletionClaim, bool, error)
}
```

[ADR-0001](../../adr/0001-transaction-bound-capabilities.md)의 같은 실제 Tx-bound capability를 사용한다.
기술 Scope는 composition/adapter만 소유한다. callback 종료 후 보관·foreign pool·중첩·pool fallback·Context service lookup·비동기 DB 작업은 거절한다.
외부 authority/Compute/Storage·큰 bytes 검증은 Tx 밖이며 public DTO/pgx.Tx/Domain Root를 공개 모듈 계약으로 넘기지 않는다.
모든 candidate_* 이름/SQL은 검토용 shape다. 실제 스키마/성능·동시성 증거가 아니다.
