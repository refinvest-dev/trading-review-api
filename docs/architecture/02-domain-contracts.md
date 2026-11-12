# 도메인과 공개 계약

상세 삭제/재처리 모델·참여 Use Case는 [Workflow 설계](../design/workflow/README.md)를 따른다.
상위 Workflow는 모듈 상태를 조율하며 별도 Aggregate/진행 상태를 소유하지 않는다.

## Aggregate와 모듈 책임

| 소유 모듈 | 소유 모델·규칙 |
|---|---|
| TradingRecord | Account/Book/ImportSession/NormalizationRun/LedgerRevision, Guard/Generation/Tombstone, DeletionRequest/ReprocessingRun, Book latest pointers |
| Analysis | AnalysisRun/Result, Metric/Finding/Evidence, 자신의 실행·취소·purge checkpoint |
| Workflow | 교차 순서와 재시도 조율, 영속 상태는 해당 모듈에 위임 |

모듈 경계와 Aggregate 경계는 다르다. 위 표가 한 모듈을 하나의 Aggregate로 묶는 것은 아니다.
NormalizationRun은 ImportSession 소속이면서 독립 실행 상태를 가진다. 별도 테이블·Worker가
있어도 Session 상태·소유권 규칙을 우회하지 않는다. Analysis Result의 세부 Entity/VO 경계는
context 도메인과 실제 변경 원자성에 따라 3단계에서 확정한다.

신규 Aggregate Root ID는 Snowflake로 생성한다. 구현·legacy UUID 보존/인계·운영 전제는
[21번](21-coding-conventions.md#aggregate-id-snowflake)을 따른다. Typed ID는 소유 Aggregate 패키지에 둔다. 내부 다른 Aggregate 참조 ID는 필요한 좁은 방향으로
import한다. 순환이면 책임 분리를 먼저 검토하고 작은 leaf ID 패키지는 실제 필요할 때 도입한다.
platform/identity는 생성 알고리즘만 소유한다. Domain의 생성/복원/전이는 모두 불변식을 검사하며
복원 시 신규 이벤트를 재실행하지 않는다. 금액·시간·큰 ID와 canonical bytes는 정본 의미를 보존한다.

## 세 종류의 공개 표면

| 표면 | 소비자 | 노출 가능 | 금지 |
|---|---|---|---|
| 모듈 root composition API | bootstrap | 공개 Deps, Module handle, HTTP/Worker 조립 | 타 모듈 Use Case에서 import |
| contract business API | Analysis/Workflow | capability, 불변 projection, 업무 오류 | internal Aggregate, SQL row, pgx.Tx, HTTP DTO |
| internal inbound port | 자기 모듈 HTTP/Worker | Command/Result, Execute 등 | 다른 모듈 직접 호출 |

root constructor의 공개 인자/반환 타입은 호출자가 이름을 붙일 수 있어야 한다. 모듈 내부 port를
Deps 필드에 그대로 노출하지 않는다. HTTP handler 반환은 composition 표면에서만 허용한다.
contract를 구현하는 내부 facade는 application에 두거나 기존 application service가 구현한다.
module.go에 권한/발행 업무 로직을 작성하지 않는다.

## 공개 capability 목록과 선행조건

아래 이름은 의미상의 capability이며 정확한 Go 메서드/DTO/wire 정의가 아니다.
실제 소비 Use Case가 생긴 능력만 구현한다. lifecycle 패키지에 모든 메서드를 묶는 거대 인터페이스를 만들지 않는다.

| 제공자/영역 | 소비자 | 요구 의미 | Tx 조건 |
|---|---|---|---|
| Record revision: published reader | Analysis admission/query | owner/Book/Revision에 고정된 검증된 projection | 읽기 정책에 따름, 쓰기 권한 보증 아님 |
| Record lifecycle: scope guard | Analysis·Workflow | 현재 scope/generation 검증·잠금 참여 | 쓰기·발행 시 기존 Tx 참여 |
| Record lifecycle: analysis pointer update | Analysis publication·Workflow | Book의 target Revision과 expected pointer/generation을 검증한 조건부 갱신 | 기존 Tx 필수, 별도 commit 금지 |
| Record lifecycle: deletion/reprocessing | Workflow | request/checklist/checkpoint·staging·Record 공개 | 원자 단계는 기존 Tx 필수 |
| Record lifecycle: staged revision access | Analysis 재처리 준비 | 같은 owner/Book/ReprocessingRun의 준비 R2만 제한 조회 | 일반 공개 reader와 분리 |
| Analysis lifecycle: cancel/purge | Workflow | Analysis 소유 상태 변경 및 checkpoint | 짧은 상태 Tx 참여, 외부 취소는 이후 |
| Analysis lifecycle: prepare/publish | Workflow | R2 고정 A2 준비/검증·최종 공개 | 준비 I/O는 밖, 최종 공개는 기존 Tx |

contract DTO는 revision/run/scope/generation/version/hash 등 소비자가 실제 확인하는 필드만 가진다.
ID는 contract가 정의한 opaque 타입 또는 검증된 문자열로 변환한다. 상대 domain ID를 import하지 않는다.
map/slice/byte buffer는 공유 mutable view로 노출하지 않고 복사·불변 사용 규칙을 정한다.
DTO로 접근 허가를 장기간 캐시하거나 현재 Guard를 대체하지 않는다.

## 직접 주입과 adapter

상대 contract가 필요한 의미를 그대로 제공하면 application이 작은 contract 인터페이스를 직접
받아 사용할 수 있다. 이 경우 application→상대 공개 contract import는 허용하며 변환 없는 adapter를 추가하지 않는다. 실제 소비 범위를 좁히는 작은 소비자 인터페이스는
같은 DTO로 정의하고 구조적 만족으로 직접 주입할 수 있다. Domain은 상대 contract를 import하지 않는다.

서명·DTO·오류 의미·사용 목적을 변환해야 하면 소비자 outbound port를 정의하고
adapter/outbound/tradingrecord가 자기 outbound port를 구현하고 상대 contract를 호출한다. 이 경우 application은 자기 port에만
의존한다. 동일 소비 지점에 불필요한 중복 경계를 도입하지 않고 코드 리뷰에서 선택 근거를 남긴다.
Workflow에도 같은 규칙을 적용한다. Workflow가 root module handle을 업무 객체로 받지 않는다.

## Guard의 유효 범위

published Revision은 불변 데이터지만 접근 허용 여부는 삭제로 바뀔 수 있다. read snapshot은
발행 권한 토큰이 아니다. admission/staging/publication/grant 각 변경 경계에서 현재 Guard를 확인한다.
Guard 잠금은 해당 Tx와 scope에만 유효하다. Tx 밖 DTO의 generation은 expected 값이며 권위가 아니다.
별도 모듈 Tx를 시작하거나 전역 lock을 잡는 facade를 만들지 않는다. Tx 결합 방식·SQL 순서는 3단계에서 정한다.

## Book latestAnalysis 포인터

Analysis가 결과의 완전성·해시·분석 상태를 검증하고 자기 결과를 저장한다. Record는 Book의
owner/Revision/Guard와 포인터 변경 조건을 검증한다. Record가 Analysis DB를 조회해 유효성을
재판정하지 않는다. 둘을 연결하는 application/Workflow가 동일 Tx에 참여시킨다.
latest의 정렬·경합 정책은 기존 context 의미와 대조해 3단계에서 확정하며 last-writer-wins를 추측하지 않는다.

일반 분석: scope 잠금 → 분석 상태/결과 검증·저장 → Record pointer 갱신 → ACK outbox → commit.
복합 재처리: R2/A2 비공개 준비 → 동일 Tx에서 Record/Analysis 공개 + pointers + lineage + 완료.
실패 시 전부 rollback하며 기존 공개 상태를 유지한다. 이 순서는 업무 책임 설명으로 SQL 잠금 순서를 대신하지 않는다.

## Store와 PublicationStore

변경용 Aggregate Store는 command-side LoadByID 복원·Insert/조건부 Update를, 조회용 Reader는
독립 View/Page projection을 담당한다. 목적·부재 의미·expected version·대량 저장 기준은
[23번](23-reader-store-contracts.md)을 따른다. command의 SELECT도 Store 책임이며 별도 read DB는 요구하지 않는다.
PublicationStore는 모듈이 소유한 여러 저장 요소의 원자적 반영을 담당한다.
Record PublicationStore가 Analysis table을 갱신하거나 그 반대는 금지한다.
외부 리소스 staging/cleanup은 DB rollback으로 되돌아간다고 가정하지 않고 영속 checkpoint로 복구한다.

## Go 타입 안전성의 한계

Go exported 타입의 zero value/복사와 typed ID 변환은 [Go 설계](11-go-design.md)를 따른다.
private field만으로 불변식·불변 DTO를 자동 보장하지 않는다. 계약의 불변성은 copy·ownership과
전이/저장 검증으로 구현한다. 같은 모듈 내부 호출도 arbitrary ActorID 생성이 허용되는 인증 경로가
되어서는 안 되며 검증된 inbound/Worker의 승인된 입력 경계로 한정한다.

## Revision 조회 크기와 수명

공개 Revision DTO에 모든 canonical record·ReviewUnit·evidence 배열을 넣어 한 번에 반환하지
않는다. 작은 immutable descriptor와 필요 필드를 제공하고 큰 집합은 고정 Revision에 대한
bounded page/cursor 또는 제한된 resource 읽기 capability로 소비한다. 전부 모으는 Reader는 피한다.
page 간 Revision/hash/order는 고정하지만 접근 가능 여부는 삭제 Guard에 따라 달라질 수 있다.
권한 발급과 읽기의 TTL·삭제 중단·reader close 책임을 contract에 명시하고 새 wire hash를 만들지 않는다.
정확한 조회 시그니처는 실제 소비자와 기존 분석 입력 계약에 맞춰 구현 시 결정한다.

## 첫 구현 범위

[Account/Book 조회](17-account-book-owner-queries.md)의 domain은 typed ID와 access policy를 소유한다.
조회 projection은 완전한 write Aggregate가 아니다. 실제 생성/변경 시 Aggregate 불변식·복원·version을
구현한다. 공개 ownerquery contract는 두 단건 조회의 작은 capability와 값 DTO만 노출하며 SDK/기술
Scope를 넘기지 않는다. 동일한 inbound port/DTO를 추가로 복제하지 않았다.

## 구체 코드 작성 기준

New/Restore/private validate·getter/업무 전이·Snapshot·event commit은 [21번](21-coding-conventions.md),
파일/package 분리는 [22번](22-package-organization.md), 상세 코드는 [예제 안내](07-recipes.md)를 따른다.
공통 AggregateRoot/Repository를 선제 도입하지 않으며 필요한 기능만 합성한다.
