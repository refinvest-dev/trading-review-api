# Ledger 내부 발행 Command·Tx 참여 카드

상태: [Use Case 후보](README.md)의 LUC-07/08. public POST PublishLedger API·새 worker engine을 만들지 않는다.
Domain Stamp 호출과 publication commit, receipt와 HTTP response를 구분한다.

## LUC-07 — PublishNormalizationRevision

| 항목 | 상세 |
|---|---|
| caller/소유 | 정상 normalization 결과를 검증·stage한 Record Worker → Record Application |
| Command | PublishNormalizationRevisionCommand: prepared Revision/Run/dispatch identity·sealed stage incarnation/ref·expected input/result pair/source generation·현재 claim의 nonce/lease 조건 |
| Result | PublishRevisionResult: Published/Existing·정확 RevisionID/Book ordinal·Session/Run/ACK identity·필요한 저장 receipt. commit 뒤 최종 성공 |
| Port | 공개 전용 PublicationStore·필요 current scope/Run/stage/unique·Tx 능력. generic Session Update/SaveAll 아님 |
| Tx owner | 이 일반 command의 작은 Tx bridge. 기술 Scope/pgx.Tx는 Application/contract에 노출하지 않음 |
| public 의미 | 별도 endpoint/새 Idempotency-Key header 없음. import durable 접수와 결과 조회에서 진행/결과가 나타남 |

1. exact transport bytes/hash를 확인해 bounded staging한 뒤 SealStage로 내용을 닫고, 그 고정 내용의
   section/count/reference·V2 supplement를 독립 검증해 MarkVerified한다.
2. 신규 ID는 business Runner 밖에서 준비하고 원 prepared intent의 ID/pin을 보존한다. legacy UUID·wire/hash ID를 재발급하지 않는다.
3. 짧은 Tx에서 검증 carrier/parent→필요 Run/Dispatch/Stage/후속 row를 합의 순서로 확보하고 fresh clock·현재
   owner/data+해당 raw Guard·Session active head·job/attempt/lease·exact input/version/result pair·같은 sealed incarnation을 대조한다.
4. Book ordinal/unique·immutable Revision/Manifest/record/membership/unit/allocation/supplement·Session ACCEPTED·Run/attempt/dispatch 완료·
   Book pointer·disposition/ACK outbox·audit를 같은 실제 Tx에 저장한다. 어느 CAS/감사/ACK 단계든 오류면 전체 rollback이다.
5. commit 후 결과를 공개한다. ACK dispatcher는 별도로 동일 ACK만 전송하며 실패를 publication 반복으로 복구하지 않는다.

public request key가 필요한 새 admission/control만 namespace fence를 먼저 확보하고 Guard 뒤 semantic claim을 판정한다.
이 Worker 발행에서 public 멱등 row를 뒤늦게 잡거나 queue claim Tx를 유지한 채 parent를 기다리지 않는다.
같은 logical success/hash는 기존 full binding의 Existing receipt로 수렴한다. 다른 hash는 conflict이며 receipt도 commit 전 provisional이다.
DB commit UNKNOWN은 원 logical key/권위 fence·영속 Revision/Session/outbox로 해소한다. nil receipt·새 ID/key·SELECT miss만으로 실패/성공을 단정하지 않는다.
stale attempt/integrity failure·raw TTL 관측만으로 DISCARDED_STALE를 보내지 않고 승인된 삭제 proof/정본 disposition을 따른다.

## LUC-08 — PublishPreparedRevision

| 항목 | 상세 |
|---|---|
| caller/목적 | 복합 재처리 Workflow가 준비한 R2를 Analysis A2와 같은 최종 Tx에서 공개 |
| Command | PublishPreparedRevisionCommand: 검증된 reprocessing/prepared ref·source/target Revision/VersionSet·expected content/lineage/scope/stage incarnation |
| Result | PreparedRevisionPublicationReceipt: exact R2/ordinal/hash/원자 변경 참조. Workflow commit 전 provisional |
| Tx owner | Workflow만. composition이 Record/Analysis 공개 capability를 같은 실제 Tx로 bind |
| 금지 | 독립 Begin/Commit·새 Runner 중첩·Record→Analysis 내부 호출·R2만 먼저 일반 Publish 공개 |

Workflow는 Compute/Storage 준비를 최종 Tx 밖에서 완료한다. 최종 callback에서 Record와 Analysis의 current data scope·
source/target·VersionSet/hash·같은 lineage/계획·stage binding을 대조하고 R2+A2·latest pair·Run 완료를 함께 commit한다.
Record는 자기 PublicationStore/Domain·Revision lineage를, Analysis는 자기 A2 결과/실행을 소유한다. caller가 만든 prepared ref만으로 권한이 되지 않는다.
parent Revision은 같은 owner/Book·self/중복/cycle 없음·source 보존 규칙을 확인한다. unknown legacy lineage를 []로 보정하지 않는다.
일반 normalization의 Session ACCEPTED/createdRevision 전이를 재처리 참여자에 그대로 복사하지 않는다.
LUC-06은 공개 Revision의 일반 admission이다. 비공개 R2 입력은 Workflow의 reprocessing/attempt/scope·stage incarnation에
결속한 좁은 prepared-read/grant 능력으로 별도 검증하고, 일반 Query에 includeStaging bool을 붙여 우회하지 않는다.

Record 반영 뒤 Analysis 오류·commit 실패면 둘 다 미공개며 R1/A1을 유지한다. provisional receipt를 사용자 성공/이벤트로 먼저 보내지 않는다.
Workflow commit UNKNOWN은 reprocessing identity와 두 모듈의 영속 상태/원 pointer pair·outbox를 권위 fence로 복구한다.
부분 read 하나만 보고 R2 또는 A2만 다시 만들지 않는다. 미공개 자원/임시 stage는 복구 가능한 cleanup checkpoint로 정리한다.
private prepare는 PERSISTED ACK 권한이 아니며 최종 공개 commit 뒤 각 모듈 outbox를 전송한다.
R2/A2의 result/ACK receipt TTL·준비/발행 판단 창은 ADR-073/lifecycle 미채택 초안의 별도 조건이다.
prepare ACK·무기한 staging 공개·새 deadline/reserve를 이 카드에서 채택하지 않는다.

두 Command의 오류는 missing/closed/foreign Tx·권한/Scope 차단·lease/head 상실·unsupported pin·hash/lineage 불일치·저장 손상·
known abort/UNKNOWN/cleanup으로 구분한다. 일반 false·HTTP status/문자열만으로 축약하지 않는다.
Root 신규 ID/createdAt/lineage의 LP 후보와 물리 저장은 미해결 조건이며 명세 표를 실제 SQL/운영 검증으로 해석하지 않는다.

근거: [Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[Publication DTO](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/ledger/LedgerPublication.kt)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)·
[P12/13](../importing-persistence/stage-publication-and-ack.md)·[통합 IT-T01~08](../importing-decisions.md)·
[재처리 정본](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_VERSIONING.md)·[후속 lifecycle 초안](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md).
