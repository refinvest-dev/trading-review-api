# ImportSession·Artifact·NormalizationRun Domain 검토

상태: **구현 전 설계 검토안**. 정본 규칙·현재 source 사실·Go 수정 후보를 구분한다.
새 업무 코드/DDL/공개 계약을 만들거나 정책을 채택하지 않는다. Account/Book의 미채택 초안도 승인된 전제로 사용하지 않는다.
기준: Go `ed2544c52c9595530da3e07c30a4113898e59269`, Context `8351e18e83c981d0199d14c74b165233ce82bd21`, Core `8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`.

## 읽기와 정본

1. 이 문서: 소유권·모델/계층·Go 패키지·공통 생성/복원 규칙.
2. [Session/Artifact](session-and-artifacts.md): 입력 slot·상태·보관 시계·삭제 경계.
3. [Run/입력 pin](normalization-run.md): 실행/전송 identity·retry·publication·ACK.
4. [source 차이와 수용 계획](review-and-acceptance.md): 수정 후보와 미실행 검증 20개, 다음 Use Case 설계.

제품 정본은 Context [Domain](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/DOMAIN.md), [Acceptance §3](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md#3-state-transition-contract),
[Import 의미](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW.md#6-import와-canonical-tradingrecord),
[Lifecycle](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_DATA_LIFECYCLE.md), [API](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_API.md)다.
입력 bytes/hash는 [Normalization Identity](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_NORMALIZATION_IDENTITY.md), 결과는
[Integrity](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md)·[Delivery](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_NORMALIZATION_RESULT_DELIVERY.md)를 따른다.
기존 문서의 업무 actor Core는 ADR-072에 따라 목표 Go로 읽되 wire/hash/enum은 바꾸지 않는다.

## Aggregate와 크기

| 모델 | 소유권·수명 | Aggregate에 넣지 않는 것 |
|---|---|---|
| ImportSession | TradingRecord의 Root. Book/owner 참조·정확한 입력 pin·상태와 원본 lifecycle의 변경 권위 | Book/Member 본체, CSV bytes, 전체 Ledger/quality/result |
| SourceArtifact | Session 소속 Entity. RECEIVED에서 0~2 role slot, validation에는 정확히 두 role | Object SDK·stream·plaintext DEK·장기 filename/audit 복사 |
| NormalizationRun | Session 소속 실행 모델/Entity. 독립 실행 상태와 immutable admission pin, 현재 attempt | 별도 업무 Root·Compute job 자체·독립 권한 판정 |
| 과거 Run/attempt | 이전 terminal 이력·retryOf/감사 참조 보존 | 무제한 history collection을 Root마다 전부 적재 |
| Dispatch·lease·ACK outbox | Application orchestration/persistence 책임. Run과 의미·원자성을 결속 | Aggregate 상태를 queue 상태로 대체·별도 Workflow Aggregate |

Book과 Session은 별도 Aggregate다. 테이블을 분리해도 Run이 Session의 소유권·current Run/generation·전이 규칙을
우회하지 않는다. Root에는 두 artifact와 필요한 현재 Run만 bounded하게 복원하는 우선안을 둔다.
과거 실행은 조회/감사 경로로 읽고 새 명시 retry는 이전 Run을 retryOf로 참조한다.
Run-only SQL 최적화는 같은 Tx에서 Session/상위 Guard·active Run·attempt/generation·lease/CAS 조건을 지키는
소비자 capability로 설계한다. 매 polling마다 모든 이력을 Load하라는 뜻도, 자유로운 RunRepository.Update 허용도 아니다.

## 계층별 권위

| 계층 | 책임 |
|---|---|
| Domain | 소속·role/입력 pin·허용 상태 전이·선택 값 조합·수명 판정. 순수 입력/명시 시각 사용 |
| Application | 인증된 actor/current owner·Account/Book/Session Guard·등록된 버전 사용 가능성·Tx·외부 작업 순서 |
| outbound port | 해당 소비자의 Store/Reader·Storage·Compute·검증/발행·ACK 능력. 필요한 작은 함수/interface만 |
| adapter | bounded streaming·SDK/암호화·실제 bytes/외부 부재 검사·DB CAS·wire DTO/오류 변환 |
| 공개 contract/workflow | 모듈 간 의미 있는 lifecycle 협력만. Session/Run 내부 객체·SQL row·key material은 노출하지 않음 |

메모리 canUpload/isCurrent나 typed OwnerID만으로 현재 권한/삭제를 증명하지 않는다. Query는 projection이며
쓰기용 Session Load는 Store 책임이다. 전체 writer 잠금/공유 carrier·Tx 능력은
[Account/Book 저장 설계](../account-book-storage/README.md)와 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)을 잇는다.
이번 문서는 실제 SQL/Port 시그니처를 확정하거나 빈 interface/package를 만들지 않는다.

## Go 생성·복원·행동의 형식

| 경계 | 우선안 |
|---|---|
| New | Application이 발급한 ID·검증한 부모 범위 값·명시 시각·정본 policy/version pin을 받음. 기본 RECEIVED/slot 0·version/generation 0 |
| Restore | 저장 Snapshot의 원 identity·시각·nullable·상태/이력 보존 후 private validate. 새 Run/이벤트/TTL/ID를 만들지 않음 |
| 업무 메서드 | RegisterArtifact/AdmitNormalization/RecordFailure/AcceptPublication/RequestRawDeletion 등 실제 전이만. 명칭은 설계 후보 |
| validate | New/Restore/전이의 structural invariant를 공유. 외부 auth/DB/Storage 검사나 HTTP 문구는 하지 않음 |
| getter/Snapshot | 필요한 값만 반환, slice/map/중첩 VersionSet/[]byte를 필요한 깊이로 복사. Entity pointer 유출 없음 |
| 실패/rollback | candidate 검증 후 반영·실패 시 원 객체 유지. rollback 뒤 객체 폐기/재조회, commit UNKNOWN은 durable 재조회 |

Domain New와 Application Create를 구분한다. 새 Session Root는 Snowflake지만 기존 Session/Artifact ID·UUID Run/
dispatch/attempt token·Compute opaque ID는 자동 변환하지 않는다. SourceArtifact는 Root 정책만으로 새 ID 형식을
선제 변경하지 않으며 기존 bigint 식별자 계약을 유지한다. ID 할당은 업무 Tx 밖이며 gap을 재사용하지 않는다.

초기 구현은 `tradingrecord/internal/domain/importing` 한 package 안에서 session/artifact/run·pin/상태를 파일로
나누는 우선안이다. private 소속 전이를 같은 package에서 통제할 수 있다. Go internal/은 내부 사용을 제한하지만
Root의 메서드 호출 순서를 자동 강제하지 않으므로 package 비공개와 Application capability를 함께 쓴다.
독립 개념/실제 소비자가 생길 때만 비순환 leaf VO/ID package를 분리한다. 문서 폴더를 그대로 런타임 package로 생성하지 않는다.
BaseAggregate/BaseRun/BaseRepository·공통 event 강제·모든 Use Case interface는 추가하지 않는다.

오류는 [24번](../../architecture/24-error-contracts.md), 시간/NULL은 [25번](../../architecture/25-time-values-null.md),
생성·깊은 복사·이벤트는 [21번](../../architecture/21-coding-conventions.md)을 따른다. 같은 Domain 오류도 새 입력/저장 Restore/
외부 결과 위반의 경로를 구분한다. 상태 문자열/HTTP status 비교·panic을 업무 분기로 사용하지 않는다.
이 패키지의 ACK·감사 event는 메모리 event queue의 clear로 영속 전송을 대체하지 않는다.

## 검증 상태와 다음 단계

이번 작업은 source/정본 대조와 문서·정본 fixture 보존 검사다. source의 init/require나 과거 CI를 새 Go 모델 검증으로
재분류하지 않는다. [20개 로컬 계획](review-and-acceptance.md#미실행-수용-계획)은 모두 미실행이다.
다음은 Create/Upload/Validate/Retry·조회/quality·raw 삭제의 Use Case 카드와 Command/Query/Result·API req/res 매핑이다.
공개 계약 변경은 Context에서 먼저 리뷰하고, 업무 구현은 명시한 범위의 구현 전환 뒤에 진행한다.
