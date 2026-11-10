# LedgerRevision Aggregate·생성/복원·불변 발행

상태: [Ledger 검토안](README.md). 정책/wire·새 schema/모델의 채택이나 실행 기록이 아니다.

## bounded Root와 값

| 영역 | 필드/값 후보 | 순수 불변식 / 외부 검증 |
|---|---|---|
| identity/범위 | RevisionID·OwnerID·BookID·source Session set·Run/provenance ref | 유효 typed ID·같은 입력 Book·MVP source Session 정확히 하나. 현재 owner는 DB Guard |
| immutable input | InputIdentity·role별 두 Artifact ID/hash·source/review zone·product/mode·terms/version | 원 inputSetHash와 exact nested VersionSet. raw locator/DEK/URI 아님 |
| result | schema/hash exact pair·resultHash·ledgerContentHash·manifestHash·section digests/counts | 지원 쌍·required section·nonnegative checked count/관계·중복 section 없음 |
| summary/근거 | bounded coverage/capability/quality·manifest descriptor·membership/supplement ref | typed 의미/required/NULL·검증 descriptor. 큰 items는 별도 immutable 저장 |
| publication | Book revisionNumber·publishedAt·필요 audit/provenance time | 한 번만 stamp·ordinal≥1. commit/Book current pointer·lineage는 외부 Tx |

Core의 COUNT_SECTIONS는 10개 count를 검증한다. artifactCoverageCount=2, excludedReviewUnitCount≤reviewUnitCount,
V1 9개/V2 10개 section과 singleton manifest/quality/supplement를 exact pair에 맞춰 검사한다.
nested positionAllocation/excluded/validation count는 실제 stage 검증으로 확인하며 count 0을 미검증/미계산의 기본값으로 쓰지 않는다.
정본 hash projection의 count/rowNumber 등 JSON number는 safe integer 한도를 검사하고 금융값·큰 opaque ID를 float64로 경유하지 않는다.
Domain metadata를 arbitrary JSON string/map으로 노출하지 않는다. adapter의 versioned row/JSON→typed Snapshot 변환과
지원 schema 검증을 분리하고, bounded metadata도 configured size/token 한도로 보호한다.

## New·Restore·Stamp

```go
// 설명용 Domain API fragment. 타입/import 생략, 실제 생성·compile 검증이 아니다.
func NewRevision(id RevisionID, input PreparedRevision) (Revision, error)
func RestoreRevision(snapshot RevisionSnapshot) (Revision, error)
func (r Revision) StampPublication(stamp PublicationStamp) (Revision, error)
```

New는 Application이 발급한 신규 ID와 명시 pin/시각·검증한 내용 참조를 받는다. private validate로 순수 구조를 검사하며
현재 시각/ID 생성·SQL/Storage·Compute 호출·새 이벤트 발행을 하지 않는다.
ID 발급 능력은 business Runner 밖에서 사용하고 prepared intent/checkpoint의 후보 ID를 보존한다.
Existing/UNKNOWN 복구에서 새 ID 발급을 성공 결과로 대체하거나 별도 중복 publication을 만들지 않는다.
Restore는 저장된 ID/pin/내용과 prepared/published 종류의 실제 저장 증거를 보존한다. published snapshot에는 유효 stamp가 필요하다.
legacy null/missing을 current policy·V1/V2 기본값으로 채우거나 새 ID/event를 만들지 않는다. 저장 이상은 입력 400이 아니다.
prepared 상태의 crash 복원도 같은 저장 identity/stage incarnation으로 하고 일반 published Reader에서 노출하지 않는다.

StampPublication은 원 객체를 변경하지 않고 같은 내용/ID에 ordinal/time만 붙인 새 값을 반환한다. 이미 stamp된 값의 재stamp는 오류다.
이 값도 callback 안에서는 provisional이다. 실제 공개는 PublicationStore의 commit이며 Domain 메서드 호출은 공개/ACK 성공이 아니다.
idempotent publication은 기존 exact Revision/ACK를 확인하는 Application/Store의 Existing receipt다. Domain의 재publish 허용으로 구현하지 않는다.
공개 후 generic Update/setter·원본 상태 초기화는 없다. 정책 변경/재계산은 새 Revision과 DAG lineage다.
parent 목록은 self/중복 parent를 순수 검증하고 같은 owner/Book·cycle 없음은 최종 Tx의 graph 검증이다.
정상 신규 Import의 known-empty parent와 legacy lineage 미상은 다르다. 알 수 없는 이력을 []로 성공 보정하지 않는다.

생성/복원/Snapshot·getter는 mutable slice/map/byte buffer를 복사하거나 immutable VO로 제한한다.
Go struct 값 복사만으로 slice/map이 deep-copy되지 않는다. 대량 membership을 복사하는 getter 대신 bounded Reader/iterator를 둔다.
nil/zero/invalid receiver의 저장은 private validate/명시 저장 검증에서 거절하며 실제 소비자 없는 Validate interface를 강제하지 않는다.

## ID와 시간의 source 차이

신규 Go Aggregate Revision ID는 [Snowflake 결정](../../architecture/21-coding-conventions.md#aggregate-id-snowflake)을 따른다.
기존 UUID Revision/Run·FK·pointer·ACK·lineage는 그대로 복원한다. **권장 typed 표현**은 신규 canonical decimal Snowflake와
legacy UUID를 구분해 보존하는 RevisionID다. New에는 신규 발급값, Restore/opaque path에는 실제 저장 identity를 사용한다.
source V5 UUID PK/FK와 `?::uuid` query에 decimal ID를 바로 넣거나 UUID 비트에 Snowflake를 숨기지 않는다.
mixed ID 저장/참조·adapter lookup·인계/rollback은 별도 물리 설계이며 이번에 column/type/DDL을 선택·적용하지 않는다.
ReviewUnit/record/snapshot 같은 semantic ID와 job/attempt/ACK를 이 Aggregate 정책으로 일괄 변경하지 않는다.

public LedgerRevision은 createdAt/publishedAt을 요구하지만 Core Root/row/V5는 별도 createdAt을 보관하지 않는다.
createdAt의 의미/영속 anchor와 legacy 표현은 명세 차이로 남긴다. Snowflake timestamp·Run.createdAt·publishedAt을 임의 대입하지 않는다.
createdAt의 정책을 Go에서 독자 확정하지 않으며 필수 public 필드가 없는 상태를 완전한 DTO라고 반환하지 않는다.
source/hash 시각은 metadata microsecond 규칙으로 일괄 정규화하지 않는다.

## 서로 다른 Hash와 최종 발행

inputSetHash는 정본 입력 identity, ledgerContentHash는 공개 CANONICAL_RECORDS section, manifestHash는 정본 manifest projection,
resultHash는 exact section digest manifest, payloadSha256는 원 transport bytes다. 하나를 다른 값의 alias로 쓰지 않는다.
service-generated Revision ID/ordinal/publication time과 공개 record/snapshot/근거 ID의 hash 포함 규칙은 다르다.
Revision ID는 Normalization result hash에 넣지 않지만 Analytics input identity에는 정본 ledgerRevisionId로 포함되므로
기존 ID 변경이 다른 입력 identity에 미치는 영향을 무시하지 않는다.
공개 semantic ID/ref는 정본 projection에 포함되므로 DB-generated ID 제외 규칙을 모든 ID 제외로 확대하지 않는다.
Core/Compute 내부 manifest/hash·JSONB 출력·일반 Go marshal/sort는 frozen 공개 oracle의 대체가 아니다.

최종 Tx는 [P12](../importing-persistence/stage-publication-and-ack.md#p12--publish-원자-단위와-receipt)의
현재 Guard/head/attempt/lease·sealed exact content·독립 검증·Book ordinal/unique·lineage/발행 조건을 확인한다.
Revision/Manifest/membership·Session ACCEPTED·Book pointer·Run completion·disposition/ACK가 함께 commit한다.
Book MAX+1의 source는 잠금 직렬화 맥락과 purge 뒤 번호 재사용/증가 정책을 함께 검증한다. gapless 번호를 보장한다고 하지 않는다.
복합 R2/A2는 Workflow 최종 Tx에만 공개한다. 준비 실패/취소면 R1/A1을 유지하며 CAS/commit UNKNOWN에 새 Revision을 반복 생성하지 않는다.

근거: [Revision](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/LedgerRevision.kt)·[Result VO](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/LedgerRevisionResult.kt)·[Stamp](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/LedgerPublicationStamp.kt)·[Metadata](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/LedgerRevisionMetadata.kt)·[Mapper](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionPersistenceMapper.kt)·
[Rows](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionRecord.kt)·[Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)·[무결성 정본](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md).
