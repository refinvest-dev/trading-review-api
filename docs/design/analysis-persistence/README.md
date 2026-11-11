# Analysis 저장 Port·SQL 상세 계약

상태: **구현 전 계약 후보**. 실제 Go interface/package·migration/SQL 실행·DB 적용 또는 제품 정책 채택이 아니다.
[저장 설계](../analysis-storage/README.md)와 [Worker AW01~11](../analysis-worker/README.md)을 소비자 메서드·receipt·CAS·제약 후보로 연결한다.
Go `117fb0d48ca567718e9f0c4d9ed37bc7aeedf64a`, Context `d6eb79cb7b4308b21e2787c3387955476f29a78c`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`, integration `171834cce4e42ed2fe6e3960d3849f8a37522c1c` 기준이다.
선행 [Go #52](https://github.com/refinvest-dev/trading-review-api/pull/52)는 merge됐다. 최신 main sync/업무 E2E는 이번에 실행하지 않았다.

## 문서와 능력 목록

| 문서 | 범위 |
|---|---|
| 이 문서 | Port 목록·Go 반환/오류·소유권/Tx binding |
| [조회·Run·접수](queries-and-admission.md) | APC-P01~07·snapshot·일반 Update·request fence·Admit/BindOnce |
| [Dispatch·복구](dispatch-and-recovery.md) | APC-P08~11·queue/lease·create/grant intent·receipt·counter/clock |
| [Stage·공개·Lifecycle](stage-publication-and-lifecycle.md) | APC-P12~15·batch/seal·원자 공개·ACK·삭제 control |
| [SQL·잠금·수용](sql-locks-and-acceptance.md) | 논리 저장 구조·index/FK·source 8건·APC-A01~16 미실행 계획 |

| ID | 소비자/능력 | 주요 메서드 후보 |
|---|---|---|
| APC-P01 | 상태/목록 Query·RunReader | GetByID, ListByBookID |
| APC-P02 | Review/Metric Query·ResultReader | GetReviewByRunID, GetMetricByRunID |
| APC-P03 | Unit/membership/근거 selection·SelectionReader | ReadUnitSelectionPage, ReadMembershipPage, ReadAllocationSelectionPage, ReadDirectSelectionPage |
| APC-P04 | command Aggregate 복원/일반 저장·RunStore | LoadByID, Update |
| APC-P05 | public request 직렬화·claim | AcquireRequestFence, CompareRequestClaim, CompleteRequestClaim |
| APC-P06 | durable 접수·AdmissionWriter | Admit |
| APC-P07 | 준비 intent·원자 입력 채택 | PrepareInputs, BindInputOnce |
| APC-P08 | 단계별 due claim/renew | ClaimNext, RenewClaim, ReleaseClaim |
| APC-P09 | Compute create intent/복구 | PrepareCreate, RecordCreateOutcome, ReconcileCreate |
| APC-P10 | grant intent/최초 effect receipt | PrepareGrantUpdate, RecordGrantReceipt, ReconcileGrantUpdate |
| APC-P11 | 검증한 상태/실패·후속 due | RecordStatusObservation, ScheduleNext, FinishFailure |
| APC-P12 | 비공개 수신/검증 stage | OpenStage, AppendBatch, SealStage, ReadSealedSectionPage, MarkVerified |
| APC-P13 | 일반/복합 결과 공개 | Publish, PublishPrepared |
| APC-P14 | 확정 ACK Outbox/delivery | ClaimAck, RecordAckOutcome |
| APC-P15 | lifecycle/control·자원 정리 | RecordControlIntent, ClaimCleanup, BeginResourceCleanup, PurgeOwnedBatch, RecordComponentAbsence, FinalizeResourceCleanup |

APC ID는 문서 내 추적 ID이며 15개 interface/table/package를 만들라는 지시가 아니다. 실제 소비자가 필요한 작은 메서드/함수를 주입한다.
모든 Port를 한 거대한 Repository/UoW·BaseStore로 묶지 않는다. Analysis 내부 port에는 자기 Aggregate가 가능하지만 공개 모듈 contract에는
Aggregate/SQL row·pgx.Tx·공통 기술 Scope·HTTP DTO를 노출하지 않는다. Query는 불변 View, command의 SELECT는 Store다.
ByID/ByRunID/ByBookID처럼 조건을 드러내고 실제 소비자 없는 ByName·SaveAll·범용 검색/암묵 upsert를 추가하지 않는다.

## 반환·오류·commit

| 상황 | 반환 계약 |
|---|---|
| 단건 조회/Load | 유효 View/Root 또는 typed 오류. zero/nil 성공·의존성 오류를 not-found로 축소하지 않음 |
| ClaimNext/ClaimAck/ClaimCleanup에 due 없음 | `(claim, found=false, err=nil)` 허용. found는 작업 존재만 의미 |
| 신규/조건 저장 성공 | exact IDs/pin·newVersion/decision을 가진 작은 receipt. callback 안에서는 provisional |
| 같은 기존 effect/publication | full binding을 대조한 Existing receipt. 같은 hash만으로 다른 source/Run을 재사용하지 않음 |
| CAS 0건 | current 조건 불일치/lease 상실/부재/차단 등. 증거 없으면 ConditionChanged로 유지 |
| 부분 DML 뒤 실패 | callback까지 error 전파·전체 rollback. false/정상 receipt로 삼키지 않음 |
| commit UNKNOWN | bridge의 안전한 outcome 오류·원 fence/영속 receipt로 복구. SELECT miss는 abort 증거 아님 |

ConditionChanged, LeaseLost, IdentityConflict, CorruptStoredState 등은 소비자 의미 후보이며 공통 HTTP 오류 enum이 아니다.
Domain 입력 오류·Restore 저장 손상·Port 오류·inbound safe response를 분리한다. `errors.Is/As`는 안전한 내부 의미 분류에 사용한다.
adapter/Tx bridge는 driver·Runner commit/cleanup 오류를 승인한 Port 의미로 변환한다. raw SQL/인자/SDK 오류를 public sentinel과
Wrap/Join/Unwrap해 모듈 경계 밖으로 전달하지 않는다. 제한된 기술 진단과 사용자 메시지는 별도다.

```go
// 설명용 내부 port 단편. import/ID/VO/receipt는 생략했으며 production 선언/compile 증거가 아니다.
type RunLoader interface {
    LoadByID(context.Context, OwnerID, RunID) (*Run, error)
}
type RunUpdater interface {
    Update(context.Context, *Run, ExpectedRun) (StoredRun, error)
}
type ReadyClaimer interface {
    ClaimNext(context.Context, ClaimQuery) (WorkClaim, bool, error)
}
```

ExpectedRun/WorkClaim의 struct 소유 자체는 권한이 아니다. 같은 Tx의 실제 current Guard·owner/source·nonce/version을 DB에서 검증한다.
New는 Application의 명시 Snowflake ID/시각·고정 입력, Load는 bounded Snapshot→Restore/private validate다.
adapter는 Root의 private field/version을 임의 수정하지 않는다. mutable slice/map/byte alias·typed nil error를 노출하지 않는다.
새 Tx/DB-only retry에는 새 binding/Restore를 사용하고 실패한 Aggregate를 재사용하지 않는다.

## 조립과 SQL 표기

[ADR-0001](../../adr/0001-transaction-bound-capabilities.md)에 따라 조립 bridge/module.go만 동일 실제 Scope를 bind한다.
업무 함수에는 작은 business capability를 전달하고 Tx lookup·nested Begin/Commit·pool fallback·callback 비동기 DB 작업을 허용하지 않는다.
Analysis SQL은 자기 데이터만 소유한다. Record Guard/Revision/근거·Book pointer는 공개 capability로 같은 Tx에 참여한다.
읽기 Port라도 교차 응답의 current Guard/snapshot이 필요하면 같은 bound read callback을 사용한다.

모든 `candidate_*` 이름·`:parameter` SQL은 검토용 shape다. 실제 schema/column·실행 문장·적용 history나 성능 증거가 아니다.
제품 정본은 Context [Persistence](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_PERSISTENCE.md), [Job protocol](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md),
[Input identity](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md), [Delivery](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md),
[Lifecycle](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_DATA_LIFECYCLE.md)다. AP01의 exact logical/source/request projection·실패 새 접수 정책은 계속 미채택이다.


## 후속 통합 판정

[Analysis 통합 판정](../analysis-decisions.md)·[리뷰 기록](../../../engineering/ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)에
AT-T01~09·Domain/Use Case/저장 요약의 보완·기존 계획 연결·제품/증적 gate를 정리했다.
APC 후보·SQL/EXPLAIN·16개 수용 계획은 미실행이며 다음은 Workflow 삭제·복합 재처리 상세 설계다.
