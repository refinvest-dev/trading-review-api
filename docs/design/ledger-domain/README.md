# Ledger Domain·조회/발행 계약 검토안

상태: **구현 전 Domain/공개 모듈 계약 후보**. 실제 Go 모델·Store·HTTP/Worker·DDL을 추가하지 않는다.
기준: Go `0c007d8c16a70d27d411878896b82b26269ab5ee`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`, Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`.
[Import 통합 판정](../importing-decisions.md) 뒤 단계이며 Context [Domain](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/DOMAIN.md),
[Persistence](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md), [API](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md),
[Normalization 무결성](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md)이 우선한다.

## 읽기 순서와 경계

| 문서 | 내용 |
|---|---|
| 이 문서 | 소유권·모델 종류·검증 책임·범위 |
| [Revision·발행](revision-and-publication.md) | Aggregate/VO·New/Restore/불변 발행·ID·hash·현재 Guard |
| [Record·Manifest·Evidence](records-manifest-and-evidence.md) | membership/provenance·ReviewUnit/Allocation·V2 supplement·privacy/삭제 |
| [모듈 계약·Query](module-contracts-and-queries.md) | Record 공개 Facade·Analysis/Workflow 소비자·C/Q/Result·public req/res 경계 |
| [source 리뷰·수용 계획](review-and-acceptance.md) | LGR-R01~R10·새 LGR-A01~A16 미실행·잔여 결정 |

여기서 공개 계약은 Go 프로세스 내부 `tradingrecord/contract/revision`·lifecycle의 **모듈 공개 경계**다.
새 Core→Go HTTP path/profile/OpenAPI를 확정하는 문서가 아니다. 기존 public API 두 Revision 조회와
Analysis 문맥의 ReviewUnit/Evidence API를 분리한다. 현재 authority/read·Import profile를 Ledger에 자동 확대하지 않는다.

| 모델 | 소유·종류 후보 | 변경/대량 데이터 |
|---|---|---|
| LedgerRevision | TradingRecord Aggregate Root | 준비 descriptor·일회 publication stamp, 공개 뒤 내용 불변 |
| ResultPin/Digest/Count/PublicationStamp | Revision 소속 immutable VO | 지원 결과 쌍·bounded section/count·Book ordinal/time. mutable pointer는 Book |
| ReconciliationManifest | Revision 소속 immutable 내용/descriptor | exactly one logical manifest. 큰 unit/match/issue는 bounded 저장/순회 |
| LedgerRevisionRecord | Revision 소속 membership relation | Revision별 고정 집합/semantic order. 다른 Revision 전체를 복사하지 않음 |
| canonical TradingRecord·SourceEvidenceSnapshot | TradingRecord 소유 불변 record/근거 identity | 동일 Book의 허용된 재사용·별도 provenance. 무조건 각 row를 새 Aggregate로 만들지 않음 |
| ReviewUnit·PositionAllocation | Revision 소속 불변 복원/배분 결과 | source-derived opaque ID·참조/금액·제외 근거. 계산은 Compute |
| analyticsInputSupplement | Revision 소속 V2 불변 보충 입력 | 논리 unit/allocation 1:1·근거/실제 금액, V1에 가짜 row 생성 금지 |

Revision은 normalization execution Aggregate가 아니다. Session 소속 Run의 lease/counter/job/ACK 상태를 Root에 합치지 않는다.
Workflow가 복합 재처리 R2/A2를 조율하며 자체 Aggregate/engine은 도입하지 않는다. Analysis는 Record의 내부 Domain/Repository를 import하지 않는다.

## 검증의 세 범위

1. Domain 순수 검증: typed ID/parent 입력 관계·지원 pin/필수 값·hash/count/digest 구조·불변 상태·복사/alias.
2. 독립 결과 검증: exact bytes·공개 canonical projection·실제 items/count/hash·referential integrity·V2 보충 관계.
3. 최종 DB Tx: 현재 owner/data+해당 raw Guard·head/attempt/lease·sealed content incarnation·unique·lineage·pointer/ACK 원자성.

Domain.validate가 DB membership 전체·현재 소유권/삭제·stage 검증 성공을 증명하지 않는다. 반대로 valid hash 문자열만으로 결과를 신뢰하지 않는다.
큰 collection을 Root 안 []Aggregate로 넣거나 `Verified bool` 하나를 권한 증거로 쓰지 않는다. proof/참조는 현재 DB binding/CAS로 재검증한다.
Go의 private field·명시 New/Restore·업무 메서드·typed error·작은 consumer interface/함수 규칙을 유지한다.
BaseAggregate/Repository·공통 event buffer·구현 소비자 없는 package를 새로 만들지 않는다.

## 현재 source와 수용 범위

Core [LedgerRevision](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/LedgerRevision.kt)은 bounded descriptor와 prepare/restore/publish를 이미 분리한다.
[Result](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/domain/src/main/kotlin/com/refinvest/core/tradingreview/domain/valueobject/LedgerRevisionResult.kt)·[Mapper](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/LedgerRevisionPersistenceMapper.kt)는 count/section/입력 pin의 구조를 검사하고, [Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)이
별도 stage/현재성/원자 저장을 처리한다. 이 세 책임을 한 Domain constructor로 합치지 않는다.
Core UUID 저장/원 JSON metadata·createdAt/lineage·Query surface와 Go typed 모델/신규 Snowflake의 차이는
[별도 리뷰](review-and-acceptance.md)에 남긴다. 기존 source·golden vector는 새 Go 검증 완료가 아니다.

## 후속 Use Case·API 매핑

[Ledger LUC-01~08](../ledger-usecases/README.md)에 Query/내부 발행 소비자·C/Q/Result·권한/read snapshot·
일반 Tx owner와 Workflow 참여·req/res 매핑과 LP01~05 미채택 후보를 연결했다.
source 리뷰 10건·새 계획 20건은 미실행이며 이 Domain 카드/기존 기술 CI의 성공을 승계하지 않는다.
