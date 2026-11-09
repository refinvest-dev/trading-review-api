# Account·Book 저장 계약 검토안

상태: **구현 전 상세 설계안**. 실제 Store/쓰기 Guard·SQL·DDL을 구현하거나 migration을 적용하지 않는다.
기준: Go `a403ccd65a38d69faf314b70d78e152f124c5827`, context `4a3933a370e5a7b152a86450aed4ed401afc3adc`, Core business source `38a804392af4f83f748da204f0265c4f8fc60215`.
context ADR-072·제품 정본과 [Tx ADR-0001](../../adr/0001-transaction-bound-capabilities.md)이 우선한다.

## 범위와 읽기

1. [Domain](../account-book-domain.md) → [8개 Use Case](../account-book-usecases/README.md) → [API mapper](../account-book-api-mapping.md).
2. 이 문서: 소비자별 저장 능력·모델/row·version/pointer·시각/ID.
3. [Tx·잠금·replay](transactions.md): 같은 Tx, 삭제 control, 멱등/UNKNOWN 복구.
4. [Root 이후 control·overlap/count](control-and-overlap.md): T02/T03 provenance/공통 carrier·membership/cleanup 범위와 수용 계획.
5. [ID·metadata·Unicode·timezone](identity-and-values.md): T04/T05 source 대조·로컬 관측·미실행 검증.
6. [환경 구분·인계](environment-handover.md): E01/E02 로컬 관측·authority/중단 gate.
7. [DB 인계·수용 계획](handover.md): 실제 적용 전 증적과 잔여 결정.

Reader/Store의 공통 명명은 [23번](../../architecture/23-reader-store-contracts.md)을 따른다.
Query는 projection만 반환하고, command에서 Aggregate를 읽는 SELECT는 Store 책임이다.
서로 다른 method/type을 한 거대 Repository에 합치거나 JPA의 save 동작을 Go에 복제하지 않는다.

## 실제 소비자별 Port 후보

아래는 8개 카드에서 도출한 **필요 능력**이다. 전부 동일 interface에 넣거나 빈 package를 생성하는 명세가 아니다.

| 소비자 | 필요한 저장 능력 | 반환/보장 |
|---|---|---|
| Get/List Account | AccountReader.GetByID/List | owner·tombstone·가시성을 반영한 AccountView/Page, bounded snapshot |
| Get/List Book | BookReader.GetByID/List | 현재 parent+Book Guard·owner/관계·items/total 같은 snapshot |
| CreateAccount | Account Insert, 멱등 claim/complete·replay 조회 | 신규 ACTIVE/version 0·mapping 동일 Tx, replay는 현재 허용된 최초 identity |
| CreateBook | parent Account LoadByID/생성 Guard, Book Insert, 멱등 | Account→Book 소속 고정·현재 parent fence, 저장과 mapping 원자성 |
| DeleteAccount | Record Account lifecycle/하위 inventory/차단·request capability | 현재 scope·version/generation 검증, 정확한 count/checklist, Analysis와 같은 Tx |
| DeleteBook | Record parent/Book lifecycle·inventory·request capability | 해당 Book만 차단, parent/다른 Book 보존 |
| 삭제 replay/status | owner-key-request 조회 또는 DeletionReader | Root purge 뒤에도 control metadata 반환, 새 claim/generation 없음 |
| 후속 purge Worker | 모듈별 request/lease/plan/checkpoint·삭제 전용 저장 | ACTIVE 허용과 별도 권한. 검증된 scope·generation·lease/attempt CAS |

LoadByID는 변경용 복원이며 caller가 ID/owner만 주면 잠금/Guard까지 자동 증명됐다는 이름은 아니다.
해당 command Store 계약에 parent/Root 잠금과 current validation을 명시한다. bool forUpdate로 하나의 method를
일반 query/권한 우회로 전환하지 않는다. 필요한 Guard/locked load 구현은 adapter 안에서 공용화할 수 있다.
기술 Scope의 active/pool 검사는 업무 Guard의 검증을 대신하지 않는다.

```go
// 자기 모듈 internal outbound port의 설명 예시. import와 나머지 타입은 생략.
type BookLoader interface {
    LoadByID(context.Context, account.OwnerID, book.ID) (*book.Book, error)
}
type BookInserter interface {
    Insert(context.Context, *book.Book) error
}
```

Store.LoadByID의 계약은 foreign/absent·owned 삭제·저장 이상/DB 실패를 구분한다. 단건 `(nil,nil)`은 쓰지 않는다.
Query GetByID와 별도이며 자연 key가 필요할 때만 LoadByLogicalKey 등을 추가한다. 이름은 유일하지 않아
LoadByName/LIMIT 1을 선제 제공하지 않는다. 한 소비자가 Insert만 쓰면 작은 interface/함수만 주입한다.
다른 모듈/Workflow에는 이 내부 Aggregate interface를 노출하지 않고 공개 business capability만 제공한다.

## New/Restore와 PostgreSQL row

| 경계 | 계약 |
|---|---|
| Application → Domain.New | 명시 ID/검증된 owner 유래 값·입력·pinned metadata. DB/clock/SDK 의존 없음 |
| Store.LoadByID | owner-filtered 현재 row/parent·Guard 확인 후 Snapshot 매핑→Restore, 저장 이력/nullable 보존 |
| Reader | 실제 필요한 필드만 projection, mutation 가능한 Aggregate 복원 불필요 |
| Domain.Snapshot | 저장용 값/깊은 복사. pgx nullable·JSON/HTTP tag·DB column명 없음 |
| adapter row | 실제 DB nullable/column/type·UTC precision 변환, raw row 외부 유출 없음 |
| Insert | version/generation 0의 신규 ACTIVE만. 기존 row 덮어쓰기·ID zero 여부로 신규 판정 없음 |
| Update | 실제 변경 소비자에서 expected version·Guard 조건으로 원자 저장, 허용 필드만 반영 |

Book root는 Account와 별도 Aggregate다. parent Account의 owner/venue/status가 최신인지 같은 쓰기 Tx에서
재검증한다. FK는 참조 무결성이고 삭제/admission 직렬화나 venue·generation·인증 authority의 대체가 아니다.
Restore 실패는 client 입력 400으로 처리하지 않고 저장 손상/미지원 이력의 문맥을 보존한다.
지원 밖 저장 값이 있으면 명시 호환성 정책을 마련하고 RestoreUnchecked/default 보정으로 통과시키지 않는다.

## Version·변경 범위·PublicationStore

신규 mutable Account/Book은 version 0, 유효한 저장 변경에 +1이다. Domain 전이가 version을 올리거나
SetVersion을 노출하지 않는다. Update는 owner/ID·expectedVersion·필요한 parent/generation/status 조건으로
한 번 저장하고 반환 version은 Tx commit 전 외부 성공으로 내보내지 않는다. overflow·affected row 0도 검사한다.
0건은 부재/owner/삭제/세대/버전 등 실패 원인을 같은 Guard 아래 확인할 수 있을 때만 구분한다.

**변경 필드 whitelist 권장안**: Account/Book 일반 변경은 실제 허용 이름/lifecycle/metadata만 갱신하고
owner/account/venue/product/mode/settlement/createdAt은 덮어쓰지 않는다. Book.latest pointer는 이 일반 저장에서
기존 Snapshot 값을 통째로 SET하지 않는다. Core Book mapper도 일반 apply에서 pointer를 바꾸지 않는다.
발행은 별도 PublicationStore가 Revision/Analysis·membership·Run/Session·pointer/CAS를 한 Tx에 반영한다.
일반 Store와 publication/bulk lifecycle writer가 root version/Guard를 어떻게 공유하는지 모든 경로에 명시한다.
별도 token을 쓴다면 version 우회를 정당화하지 말고 상호 conflict 조건을 검증한다.

실제 Rename/일반 Update API는 없다. creation만 구현할 때 Update를 선제 생성하지 않는다.
삭제 구현 단계에는 실제 lifecycle 소비자가 생기므로 Load/조건부 상태 저장을 설계하되 broad CRUD 대신
목적이 드러나는 lifecycle capability로 좁힐 수 있다. 재시도/no-op에 불필요한 version 증가를 만들지 않는다.
Core의 flushTradingSnapshot은 값이 안 바뀌어도 force increment한다. Go의 no-op 생략 규약과 차이가 있으므로
JPA 영속 동작을 그대로 포팅하지 않고 실제 업무 변경·멱등 접수의 의미로 검증한다.

## metadata precision: 이전 권장안 수정

Core `TradingJpaSnapshots.kt`는 `plusNanos(500).truncatedTo(MICROS)`를 사용한다. 기존 Go Domain 카드의
"새 metadata microsecond truncate"는 검토안이었으며, 이번 source 대조를 반영해 **Core와 동일한 microsecond
반올림 후 Application에서 시각을 pin하는 안**을 우선 권장한다. 실행 검증/정책 채택은 아직 아니다.

| 입력 예 | 반올림 후보 | 이전 truncate와 차이 |
|---|---|---|
| .123456499 | .123456 | 동일 |
| .123456500 | .123457 | truncate의 .123456과 다름 |
| 23:59:59.999999500 | 다음 날 00:00:00.000000 | 날짜 경계 carry를 검증해야 함 |

이 예시는 2026년 등 현대 UTC metadata를 기준으로 한 값 설명이다. 실제 허용 범위·최댓값 overflow/
경계 시각·DB target column precision을 확인하고 Go의 구체 표현을 검증한다. 기존 row의 createdAt을 재작성하지 않는다.
새 Domain.New/전이 전에 값이 고정돼야 최초 응답·DB 저장·replay에서 정밀도 차이가 나지 않는다.
Core source상 최초 생성 Result는 원래 clock 값을 쓰고 replay는 저장값을 읽을 수 있어 차이 가능성이 있다는
**코드상 추론**이며 실제 HTTP 차이를 측정한 증거는 아니다. adapter에서 authoritative 저장 결과를 받는 대안도 비교한다.

복원 시각은 DB에 저장된 instant 그대로 보존한다. UTC/monotonic 제거와 precision 정규화는 구분한다.
원본 거래/source/hash 시각·영속 deadline·lease DB 권위 시각에 이 metadata 규칙을 일괄 적용하지 않는다.
bulk child 변경의 updatedAt/요청 revokedAt 의미도 따로 정의한다. Core cascade의 GREATEST(updatedAt,요청시각)를
모든 메서드의 clock 보정 수단으로 일반화하지 않는다.

## Snowflake와 신규 생성 단위

Snowflake 선택은 확정, 현 per-ID DB allocator의 운영 채택/최적화는 재검토 gate다.
현 구현을 사용하는 경우 추천 흐름은 다음과 같다.

1. 인증/입력·기존 semantic fingerprint를 확정한다.
2. 필요하면 committed mapping의 read-only replay 경로로 이미 완료된 요청을 확인한다. read miss는 미접수 확정이 아니다.
3. 새 작업 가능성이 있으면 business Tx 밖에서 후보 ID와 metadata를 준비한다. 부모/Guard는 이후 Tx에서 다시 확인한다.
4. 짧은 business Tx에서 scope·멱등 uniqueness를 최종 판정하고 신규 또는 기존 결과를 저장/조회한다.
5. commit 확인 뒤 성공 반환. 경쟁/rollback/replay로 사용하지 않은 ID는 버리고 재사용하지 않는다.

fast replay lookup은 실제 소비자가 있을 때만 추가하며 correctness 필수 단계는 최종 atomic claim이다.
ID 예약은 접수/권한 증명이 아니다. 모든 retry마다 새 key/ID로 논리 작업을 만들지 않는다.
현 allocator를 business Runner 안에서 중첩 호출하거나 Context를 Background로 바꿔 우회하지 않는다.
node/authority table·legacy high-water·다른 local generator·backup/restore·timeout/SLO 확인 전 runtime에 연결하지 않는다.

## 현재 source와 후속

- [Core Store/mapper/precision](https://github.com/refinvest-dev/core-api/tree/38a804392af4f83f748da204f0265c4f8fc60215/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence)
- [현재 Go Account](../../../internal/modules/tradingrecord/internal/domain/account/account.go),
  [Book](../../../internal/modules/tradingrecord/internal/domain/book/book.go),
  [ownerquery](../../../internal/modules/tradingrecord/internal/adapter/outbound/persistence/ownerquery/reader.go)
- [Snowflake ADR](../../adr/0002-durable-snowflake-allocation.md), [기존 DB 인계](../../../engineering/DATABASE_HANDOVER.md)

다음 구현 후보를 나열한 문서이며 여기의 port/예제를 파일로 생성하지 않는다. [Tx 문서](transactions.md)의
전체 writer/삭제 control·UNKNOWN과 [인계 gate](handover.md)를 함께 리뷰한 뒤 범위를 확정한다.

## T01~T03 source 후속 리뷰

T01은 기존 scope 앞에 Root-independent 공유 Account control carrier를 두는 우선안과 writer graph·
fresh snapshot claim SQL을 [transactions](transactions.md#t01-후속-source-대조와-writer-graph)에 구체화했다.
T02/T03은 [control-and-overlap](control-and-overlap.md)에 Session 0개·Root 이후의 공통 관계/잠금,
count/cleanup 범위·늦은 식별자·parent/child/remediation을 정리했다. 물리 carrier 선택·backfill/retirement와
18개 새 기술 수용 계획은 미채택/미실행이며 기존 표본 fixture의 성공과 구분한다.
다음은 T04/T05의 ID/metadata·E01/E02 운영 인계 증거를 좁히는 단계다. 업무/DDL은 생성하지 않는다.
