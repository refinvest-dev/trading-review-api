# Analysis 저장·트랜잭션 설계

상태: **구현 전 기술 우선안·제품 후보 미채택**. Go Store/Reader/Worker·SQL/DDL·공개 API를 구현하는 변경이 아니다.
[Domain](../analysis-domain/README.md) → [Use Case](../analysis-usecases/README.md) →
[Context 계약](../analysis-contract-review.md)·[HTTP 초안](../analysis-http-contract-draft.md) 다음 저장 설계다.
AP01~06·ADR-078 및 다른 Context DRAFT의 채택은 별도다.

## 읽는 순서

1. 이 문서: 저장 소유권·작은 소비자 Port·Aggregate 복원과 갱신.
2. [접수·입력 준비](admission-and-preparation.md): 원 key/pin·Run/Dispatch·두 입력의 once-only binding·자원 채택.
3. [Tx·잠금](transactions-and-locks.md): 같은 실제 Tx·공통 lock graph·CAS/clock·UNKNOWN 복구.
4. [발행·Lifecycle](publication-and-lifecycle.md): sealed stage·일반/복합 공개·ACK·삭제/인계.
5. [조회·근거](read-models-and-evidence.md): 현재 Guard·동일 응답 snapshot·selection/page·Record exact batch.
6. [source 리뷰·수용 계획](review-and-acceptance.md): AST-R01~10·새 AST-A01~24 미실행 계획·후속 범위.

## 조사 기준과 정본

| 저장소 | 고정 SHA | 이번 역할 |
|---|---|---|
| Go | `61d93bf434eb49d4f4f29a73cf46daab26e554d4` | Tx-bound Runner·기존 Domain/Use Case/HTTP 문서 |
| Context | `d6eb79cb7b4308b21e2787c3387955476f29a78c` | 제품·정확 hash/state/lifecycle·미채택 계약 |
| Core | `3eb596eda23c94ec883ade2b34f694988d364b6a` | 실제 Revision Reader/input builder·Artifact 구현 대조 |
| Compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` | Analytics runtime 저장·입력/hash·terminal/ACK 대조 |
| integration | `171834cce4e42ed2fe6e3960d3849f8a37522c1c` | 계약 선행 검사·증적 소유권. 이번 변경 없음 |

제품 정본은 Context [Persistence](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_REVIEW_PERSISTENCE.md),
[Input identity](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md), [Job protocol](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md),
[Result integrity](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md), [Delivery](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md),
[Lifecycle](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_DATA_LIFECYCLE.md), [Versioning](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_VERSIONING.md)다.
Go 내부 방식은 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)·
[Reader/Store](../../architecture/23-reader-store-contracts.md)·[오류](../../architecture/24-error-contracts.md)를 따른다.
Core #130과 규칙 PR integration #60·Context #63·Go #50의 merge를 확인했다. 이 사실만으로 최신 main sync/E2E나 제품 채택을 선언하지 않는다.

## 저장 소유권과 필요한 능력

Analysis는 Run·접수 receipt/논리 claim·입력 준비 intent·자기 dispatch/claim·result stage/불변 결과·selection index·ACK Outbox·자기 purge checkpoint를 소유한다.
TradingRecord는 Account/Book/Revision·Manifest/supplement/원 근거·Scope Guard/Generation/Tombstone·Book pointer를 소유한다.
Workflow는 모듈 소유 checkpoint를 조율하며 독립 Aggregate/engine/진행 테이블을 새로 소유하지 않는다.
같은 DB를 써도 Analysis adapter가 Record 테이블을 직접 읽거나 갱신하지 않는다.

| 실제 소비자 | 작은 Port/능력 후보 | 반환/원자성 |
|---|---|---|
| 상태/목록 Query | RunReader.GetByID / ListByBookID | 현재 scope·visibility를 적용한 bounded View/Page |
| Review/Metric Query | ResultReader.GetByRunID / GetMetricByRunID | exact published result·typed immutable projection |
| Unit/근거 Query | SelectionReader·Record 공개 exact batch | Analysis page/order/total + 같은 Revision의 완전 facts |
| 접수 | AdmissionWriter.Admit | Run PENDING+Dispatch+처음 pin/claim/receipt, 동일 Tx |
| Run 내부 전이 | RunStore.LoadByID / 조건부 Update | bounded Aggregate 복원·허용된 runtime 상태만 CAS |
| 입력 준비 | PreparationStore·InputBindingWriter.BindOnce | 원 preparation intent·둘 모두/없음·한 번 고정 |
| Worker | Dispatch claim/CAS·원 create/grant intent | claim Tx 분리·현재 parent/attempt 재검증 |
| 결과 수신/검증 | StageWriter·검증된 stage Reader | bounded append→seal→exact incarnation 검증 |
| 일반 발행 | PublicationStore.Publish + Record pointer 참여 | 결과/Run/pointer/disposition/ACK 원자 commit |
| 복합 발행 | 공개 prepared publication capability | Workflow Tx 참여·자체 Begin/Commit 없음 |
| 삭제/ACK/정리 | lifecycle control·ACK claim/CAS·cleanup receipt | Root ACTIVE와 다른 제어 권한·실제 부재 proof |

표의 행은 package/interface 생성 목록이 아니다. 실제 소비 범위로 쪼개고 구조적 interface 만족·함수 주입을 허용한다.
같은 signature/DTO/오류라면 중복 wrapper를 만들지 않는다. 상대 모듈에는 내부 Aggregate/SQL row·pgx.Tx를 노출하지 않는다.

```go
// 자기 모듈 internal port의 설명용 단편. ID/VO/View/import는 생략했다.
type RunReader interface {
    GetByID(context.Context, OwnerID, RunID) (RunView, error)
    ListByBookID(context.Context, RunPageQuery) (RunPage, error)
}

type RunStore interface {
    LoadByID(context.Context, OwnerID, RunID) (*Run, error)
    Update(context.Context, *Run, int64 /* expectedVersion */) (int64, error)
}

type AdmissionWriter interface {
    Admit(context.Context, AdmissionIntent) (AdmissionReceipt, error)
}
```

실제 선언/compile 증적이 아니다. 읽기 전용 Query는 mutable Aggregate를 반환하지 않는다.
변경할 Aggregate의 SELECT는 Store 책임이며 LoadByID는 owner/parent/current Guard·잠금 조건을 계약에 포함한다.
Run을 이름으로 변경하는 소비자가 없으므로 LoadByName·범용 CRUD·SaveAll을 만들지 않는다.

## 생성·복원·일반 Update의 한계

Application이 주입된 Snowflake 능력으로 신규 Aggregate ID를 준비하고 Domain New에 명시 ID/시각·검증한 pin을 전달한다.
Load는 row→bounded Snapshot→Restore/private validate다. 현재 default/version 선택·신규 이벤트를 다시 실행하지 않는다.
Metric/근거 전체를 Run에 attach하지 않고 immutable handle·counts/hash/검증 receipt·현재 실행 descriptor만 복원한다.
Snapshot/getter의 slice/map/byte를 복사하며 typed nil·부분 입력 binding·저장 손상을 정상 zero value로 숨기지 않는다.

신규 저장은 명시 Insert 의도이나 **실제 접수는 AdmissionWriter가 Run Insert+Dispatch+mapping을 한 Tx로 수행**한다.
Run.Insert만 호출하는 public 생성 경로를 추가하지 않는다. 일반 Update는 progress/승인한 실행 전이 등 필요한 mutable 필드에 한정한다.
source/config/version·고정된 input binding·terminal FAILED/COMPLETED·logical claim·Book pointer·ACK decision을 범용 Update로 우회하지 않는다.
그 변경은 BindOnce/FinishFailure/Publication/lifecycle 전용 원자 능력이다. terminal failure도 Run·Dispatch·필요 logical claim/cleanup을 함께 저장한다. JPA save/upsert·전체 graph cascade를 포팅하지 않는다.
expectedVersion n의 성공은 n+1이며 callback receipt는 commit 전 provisional이다. version overflow·영향 row 0·부분 DML 오류는
[Tx 문서](transactions-and-locks.md)의 분류/rollback을 따른다. 실패한 Tx의 mutable Root/capability는 재사용하지 않는다.


## 후속 Worker 실행 명세

[Analysis Worker](../analysis-worker/README.md)에 AW01~11·원 create/update intent/receipt·counter/clock·
유한 보관 창의 UNKNOWN·수신/발행/ACK·Analytics remote absence gate·drain/join을 상세화했다.
source 10건·새 28개 수용 계획은 미실행이다. 저장 설계의 후보 원자성/물리 검증·제품 정책 gate는 그대로 남는다.
