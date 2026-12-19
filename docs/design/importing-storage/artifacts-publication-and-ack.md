# Artifact·Staging·Publication·ACK 저장 경계

상태: [저장 설계](README.md). 실행한 Artifact 등록·로컬 저장 검증은 각 구현 절에 기록한다.
[Tx·Guard](transactions-and-guards.md)의 현재성·시각·rollback/UNKNOWN 규칙을 함께 적용한다.

## 업로드와 Object 채택

preflight owner/Session 상태 확인은 장시간 stream 낭비를 줄이는 단계다. 최종 등록은 encrypted bytes·hash/size·
형식 검증/Storage write/verification 후 현재 Guard/generation·slot·멱등성을 짧은 Tx에서 다시 확인한다.
role/hash가 같아 기존 Artifact로 수렴해도 새 후보 Object를 DB에 참조시키거나 기존 descriptor를 덮어쓰지 않는다.
그 요청의 A fingerprint는 type/size/dialect도 포함하며 filename은 identity 밖이라는 미채택 후보/legacy 의미를 구분한다.

| Resource 상태 | 저장/정리 능력 |
|---|---|
| 임시 upload/staging | private resource ID·scope/작업 lease·cleanup 재개 정보. 완료 Artifact/role slot 아님 |
| 검증된 Object 후보 | raw hash/size·encryption descriptor·불변 연결 ID. final DB 채택 전 정상 접근 불가 |
| DB 채택 완료 | Session/Artifact·key mapping과 원자 연결. 필요한 public View만 노출 |
| 미채택/예외/UNKNOWN | 영속 adoption/fence·참조/lease/grace·cleanup checkpoint로 재조정. SELECT miss만으로 삭제 금지 |
| purge 완료 | 실제 Object/임시·독립 copy/DEK 가용성 부재와 검증한 claim에 따른 완료 CAS |

Store는 일반 object path·DEK·driver model을 public Result에 내보내지 않는다. raw descriptor는 실제 storage/admission
consumer 범위 안에서 private 타입으로 쓰며 동일 Root 소속/role/hash를 결속한다.
inbound stream Close·bounded 읽기/취소 join 책임은 [HTTP 후보](../importing-http-contract-draft.md)를 따른다.
DB rollback이 Object rollback은 아니다. catch/finally cleanup의 성공을 보장하거나 cleanup 오류로 확정 commit을 실패로 바꾸지 않는다.

Core Storage/workspace는 publication 후보/lease·slot별 copy purge와 DB 참조 조회를 사용한다.
orphan service의 1시간 grace/20개 batch·600초 미만 중단 등 숫자는 현재 source 관측이며 Go 운영 정책으로 자동 채택하지 않는다.
명확한 durable adoption/cleanup capability를 먼저 설계하고 실제 장애/재기동·DB UNKNOWN·copy 경합으로 확인한다.

## Artifact 등록의 격리 구현

[Go 등록 경계](../../../internal/modules/tradingrecord/contract/importartifact/register.go)는 신뢰된 호출자가
현재 권위를 확인한 owner, 검증된 암호화 Object, 업로드 전 확인한 Book/Session/Session generation과
미리 할당한 Artifact ID를 받는다. [저장 경로](../../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/importing/artifact_registration.go)는
기존 PostgreSQL 테이블에서 Account→Book→Session을 잠그고 현재 owner, tombstone, ACTIVE 부모,
RECEIVED 상태와 Session generation을 다시 확인한다. Object I/O는 이 경계 바깥이다.

- 신규 slot은 Artifact와 Session row version, `uploadTradingImportArtifact` 키 매핑을 함께 커밋한다.
  업로드 시각은 DB 저장 시각이고 초기 raw 만료는 그 시각의 24시간 뒤다. filename은 기존 Core 신규 행과 같이 NULL이다.
- 원 키 fingerprint는 기존 Core의 UTF-8 길이+NUL framing으로 계산한다. Session ID·role·raw SHA-256·byte size·
  content type·dialect가 입력이다. 같은 key와 동일 입력은 현재 원 Artifact 메타데이터를 반환한다. 다른 key의
  같은 role/hash는 기존 ACTIVE Artifact에 그 key를 매핑하며 기존 descriptor와 Session row version을 보존한다.
- Session이 아직 등록 가능한 경우, 현재 세대로 확인한 같은 키의 재호출은 Core처럼 raw 삭제 뒤 남은
  원 Artifact 메타데이터를 반환할 수 있다. 이때 raw 접근 가능 여부는 false다. 삭제된 슬롯에 대한 신규 키는
  같은 role/hash로도 Artifact를 다시 생성하지 않는다.
- commit 응답이 유실되면 결과를 UNKNOWN으로 보존한다. 같은 원 키와 입력으로 영속 매핑을 확인한다.
  `Created=false`에는 원래 후보가 이미 채택된 경우가 포함된다. 후보를 정리하려면 Artifact·Object
  참조와 재조정 상태를 별도로 검증해야 한다.

[PostgreSQL 테스트](../../../internal/modules/tradingrecord/tests/integration/importcreate/artifact_registration_test.go)에서
Core fingerprint, slot 재호출, stale generation, 매핑 실패 rollback, commit 응답 유실 및 실제 Book 삭제와의
두 커밋 순서를 검증한다. 이 등록 경계는 신뢰된 호출자용이고, Member 권위 재검증은 아래 로컬 업로드 조립에 둔다.
multipart/filename 처리와 raw-only/Session 삭제 및 Validate의 운영 writer 경합은 후속 범위다.

## 로컬 Artifact 업로드의 격리 구현

[업로드 경계](../../../internal/modules/tradingrecord/internal/application/importing/upload_artifact.go)는 신뢰된 호출자가 확인한
owner, 요청 입력과 업로드 권위 응답의 Member revision을 받는다. 짧은 DB preflight에서 Member와
Account→Book→Session의 현재 세대를 확인한 뒤 Tx를 종료한다. Snowflake ID 할당, source 읽기, 암호화,
키 보호와 파일 검증을 Tx 밖에서 수행한다. 등록·replay Tx에서 Member revision과 현재 Guard·세대를 다시
확인한다. [Member 잠금과 경합 검증](../../../engineering/IMPORT_ARTIFACT_UPLOAD_MEMBER_VERIFICATION.md)에 Auth SQL,
HTTP 조립과 운영 수용의 남은 범위를 기록했다.

[로컬 저장소](../../../internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal/storage.go)는 Core의
`RIA1` header, 12-byte nonce, AES-256-GCM tag와 Artifact ID AAD를 유지한다. 경로에는 Core와 같은 RAW 슬롯 digest와
무작위 UUID를 사용한다. 키 제공자는 독립 경계에서 Core 형식의 DEK wrap/unwrap을 수행하며 Go가 일반 설정이나
환경변수로 키를 읽지 않는다. JVM에서 생성한 고정 fixture로 복호화하고, Go가 쓴 파일을 동일한 형식으로 다시 읽어 검증했다.
[Core 저장 구현](https://github.com/refinvest-dev/core-api/blob/7b246a7feadb89c0f0f9f280a484a50a6f060279/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalEncryptedRawArtifactStorage.kt)

읽기는 선언 크기와 그 뒤의 한 바이트로 제한한다. 실제 크기와 SHA-256이 일치해야 저장을 진행한다. 표준 GCM의
단일 메시지 암호화를 사용하므로 한 요청에 최대 50 MiB와 tag 크기의 버퍼를 확보해 제자리로 재사용한다.
저장소에 지정한 동시 처리 수로 메모리 사용을 제한한다. HTTP의 metadata-last와 읽기 취소·deadline은 후속 검증 범위다.
[Go cipher AEAD](https://pkg.go.dev/crypto/cipher#AEAD)

암호문만 private staging에 쓰고 파일을 sync한 뒤, 키를 다시 풀어 GCM tag와 평문 크기·SHA-256을 확인한다.
검증된 파일을 같은 root에서 기존 경로를 덮어쓰지 않는 hard link로 Object 경로에 둔다. 접근은 보호된 테스트 root로 제한했다.
운영 파일시스템의 전원 장애·공유 접근·Core 인계 검증은 별도다. [Go Root.Link](https://pkg.go.dev/os#Root.Link)

- DB 채택이 성공하면 그 Object를 보존한다. 미채택을 확정한 후보는 private discard로 이동한 뒤 제거한다.
  폐기 이동 뒤 제거가 실패하면 기존 제한 배치로 다시 시도할 수 있다.
- DB 커밋이 UNKNOWN이면 새 Object를 보존한다. 같은 키 재호출은 실제 PostgreSQL의 기존 매핑으로 복구한다.
  아래의 후보 원장이 만료 뒤 전송되지 않은 COMMIT과 채택 성공을 구분한다.

[통합 테스트](../../../internal/modules/tradingrecord/tests/integration/importcreate/artifact_upload_test.go)에서
정상 채택·replay, DB 실패, 실제 커밋 응답 유실, 준비 중 Book 삭제와 최종 재검증을 확인한다.
[파일 테스트](../../../internal/modules/tradingrecord/internal/adapter/outbound/storage/rawlocal/storage_test.go)는
JVM fixture, 크기·해시·스트림 오류, 재시작 뒤 확정 폐기 재시도를 검증한다.

## 프로세스 중단 뒤 후보 재조정

[Go 전용 DDL](../../../migrations/tradingrecord/0001_raw_upload_candidates.sql)은 기존 Trading Review baseline 위에
후보 원장 하나를 추가한다. 시작 시 자동 적용하지 않는다. 격리 테스트는 동일 SQL을 사용한다.
로컬 root의 고정 UUID로 정리 범위를 제한하고 SQL에는 후보 ID·Object locator·Scope·만료와 폐기 여부만 보관한다.
원장에 wrapped DEK, raw, filename, idempotency 원문을 보관하지 않는다. root/session 삭제 뒤에도 미결 파일을 찾을 수 있도록
Candidate의 parent FK를 두지 않는다.

1. Object별 파일 잠금을 얻고 Account→Book→Session 순으로 현재 Guard·세대를 다시 확인해 후보 원장을 커밋한다.
   같은 파일 잠금 아래에서 빈 staging inode를 생성한 뒤 저장 Adapter가 입력을 읽어 암호화한다.
   HTTP의 multipart 메모리 버퍼는 이 원장보다 먼저 준비될 수 있다.
   삭제가 후보 접수에 앞서 커밋되면 후보 행과 staging 파일이 생기지 않는다.
   원장 커밋 이후 파일 생성 전 종료된 후보는 재시작 시 같은 identity로 정리한다.
2. 로컬 Upload의 등록 Tx는 Member를 확인하고 공유 잠금을 얻은 뒤 후보 행을 `FOR UPDATE`로 잠근다.
   그 뒤 기존 Account→Book→Session과 원 키 잠금 순서를 사용한다.
   만료·폐기된 후보로는 등록할 수 없다. 새 Object 참조를 저장한 동일 Tx에서 후보 행을 없앤다.
   기존 다른 Artifact로 수렴한 경우에는 같은 Tx에서 새 후보를 폐기로 바꾼다. 원장 관리 후보를 준비하는 호출자는 로컬 Upload 조립의 등록 경로를 사용한다.
3. 복구는 자기 root의 만료 후보와 owner가 같고 ImportSession 또는 Book tombstone이 있는 후보를 제한 개수로 조회한다.
   ImportSession·Book 삭제가 커밋되면 해당 후보의 TTL을 기다리지 않는다. 채택과 같은 행을 잠근 뒤
   다음 READ COMMITTED 문장에서 Object 참조를 확인한다. 예상 밖 참조가 있으면 보존한다.
   정리 결정을 먼저 커밋하고 파일 I/O를 실행한 뒤 부재를 확인한 후보의 원장을 제거한다.
   [PostgreSQL READ COMMITTED](https://www.postgresql.org/docs/17/transaction-iso.html#XACT-READ-COMMITTED)
4. 빈 예약 생성, staging 쓰기·검증·Link와 파일 정리는 같은 로컬 OS 파일 잠금으로 직렬화한다.
   Object 경로 hash로 선택하는 잠금 파일은 최대 256개이며 다른 프로세스가 열어 둔 잠금 파일은 지우지 않는다.
   정리는 staging 경로부터 unlink하고 Object와 discard를 차례로 제거한 뒤 세 경로가 모두 비었는지 확인한다.
   뒤늦은 준비는 같은 staging 파일을 다시 만들지 못한다. 로컬 파일시스템 오류가 나면
   폐기 원장을 보존한다. 만료는 업로드 예약 기간이며 Browser 취소나 Book purge의 완료 시각을 뜻하지 않는다.

[복구 테스트](../../../internal/modules/tradingrecord/tests/integration/importcreate/artifact_recovery_test.go)는
동일 root 재개, 다른 root 격리, DB 잠금 대기, 실제 COMMIT 미전송, 늦은 준비 및 실패한 파일 제거의 재시도를 확인한다.
Book 삭제가 진행 중인 staging 쓰기를 추월해 부재를 선언하지 않고, 잠금이 해제된 뒤 후보를 제거하는 경우도 검증한다.
ImportSession tombstone은 Go의 삭제 접수가 아직 없어 합성 행으로 확인하며, 다른 owner·대상·종류의 tombstone은 후보를 만기로 만들지 않는다.
[업로드 테스트](../../../internal/modules/tradingrecord/tests/integration/importcreate/artifact_upload_test.go)에서
COMMIT 응답이 유실되어도 채택 상태와 Object가 함께 보존되는지 확인한다.
[Worker의 명시 복구 모드](../../architecture/16-runtime-foundation.md#raw-upload-recovery-worker)가
`RecoverCandidates`를 주기적으로 호출한다. 운영 DB baseline·role·root 인계, 원장이 없는 과거 Object/빈 예약 점검,
Book purge의 실제 부재 증명과 다른 저장소의 게시 경쟁은 별도 수용 대상이다.

## durable 접수와 Worker 저장

AdmissionWriter는 current Session·정확 두 role/raw·input/version/결과 쌍·현재 generation을 검증한 계획을 받는다.
Session VALIDATING/head·새 Run/Attempt/Dispatch/audit와 public mapping은 함께 commit한다.
자동 attempt retry와 명시 새 Run·retryOf는 다른 단위이며 원 계산 pin을 현재 설정으로 덮어쓰지 않는다.
Run-only SQL 최적화가 필요해도 Session/current Run·owner/Guard/lease/CAS 조건을 작은 bound capability에 명시한다.

queue claim→commit→제출 전 scope 검사→외부 Compute→receipt 저장→결과 준비의 각 짧은 단위를 연결한다.
새 create key로 timeout을 회피하거나 제출 결과 UNKNOWN에서 원 attempt/grant를 교체하지 않는다.
claim/Compute 장기 실행/lease/결과 전송/ACK에는 각각의 counter·budget/시계·멱등 의미가 있다. 이번 표는 Worker 엔진 상세화를 대체하지 않는다.

## bounded StageStore

| 단계 | 최소 저장 조건 |
|---|---|
| descriptor 고정 | Run/job/payload/attempt/source generation·input/version·결과 schema/hash 쌍·byteSize/transport SHA·policy/expiry/content encoding |
| 수신 | 제한 spool에서 원 bytes의 transport hash/size를 먼저 검사, parse/stage는 유효한 lease/current binding 아래 bounded 단위 |
| item stage | section+semantic identity별 idempotent 저장. 같은 identity/다른 내용은 conflict. 상태/Run만 같다고 재사용하지 않음 |
| 독립 검증 | 실제 count/unique identity·section/overall/manifest hash·근거 referential integrity·V2 supplement 대응 |
| 검증 완료/폐기 | exact descriptor·현재 input/lease에 결속한 checkpoint. 일반 Reader로 노출하지 않음 |

전체 배열·manifest/quality를 Go heap에 모으는 API를 요구하지 않는다. batch visit/row iterator·제한된 buffer와 Close/join을 계약에 둔다.
DB JSONB의 출력 문자열/locale ORDER BY를 정본 canonical bytes로 사용하지 않는다.
Core V7은 item_sort_key와 C collation으로 UTF-16 identity 순서를 관리한다. Go byte/rune sort와 같다고 가정하지 않는다.
저장 JSON은 typed semantic 값으로 복원/검증하며 transport payload SHA와 semantic resultHash를 분리한다.

검증 완료 checkpoint가 이후 다른 attempt가 바꾼 rows를 승인하면 안 된다. descriptor binding·stage 상태/lease/version을
최종 발행 Tx까지 유지/재검증한다. source의 개별 stage SQL에 이 조건이 전부 보이지 않아도 caller의 동일 Tx 검증 계약과
전체 경로를 함께 조사한다. 검사 없는 `SaveStage(runID, json)`를 새 공통 Store로 노출하지 않는다.

## PublicationStore의 원자 공개

최종 current Guard/head/attempt/version/lease·source 유효성·검증한 staging과 결과를 대조하고 다음을 하나의 실제 Tx에서 확정한다.

```text
immutable Revision·manifest·evidence/canonical record·membership/ReviewUnit/allocation
  + 검증한 V2 analyticsInputSupplement (해당 결과 쌍에서만)
  + Session ACCEPTED/createdRevision/정당한 terminal raw anchor
  + Run/Attempt/Dispatch의 완료 상태
  + Book latest pointer/revision number
  + 결과 disposition/ACK Outbox/audit
```

같은 logical input/VersionSet/결과 쌍의 성공은 하나로 수렴하고 같은 identity/다른 result hash는 조용히 덮어쓰지 않는다.
새 Session의 같은 CSV를 raw hash만으로 같은 import로 합치지 않는다. inputSetHash/provenance와 Book-scoped record reuse는 별개다.
Book 아래 revisionNumber는 해당 직렬화/unique constraint와 overflow 정책으로 보호한다. Core의 MAX+1은 Book lock 맥락과 함께 읽고
parent lock 없는 단독 번호 발급으로 복제하지 않는다. 공개 pointer는 fully verified 결과만 가리킨다.

V2 supplement는 논리적 unit/allocation 1:1·evidence/금액 결속을 검증해 Revision과 함께 불변 저장한다.
Core V8의 unit별 FK/JSON과 논리 대응을 혼동하지 않는다. V1/legacy에는 누락 값을 0으로 채우지 않는다.
복합 재처리 R2/A2는 Workflow 최종 단일 Tx에서 함께 공개한다. 일반 normalization publication을 먼저 호출해 R2만 공개하지 않는다.

**짧은 최종 Tx는 검증할 성능 목표다.** Core는 DB 안에서 대형 INSERT SELECT·JSON 집계를 수행한다.
Go heap이 bounded라고 DB의 lock/쓰기/집계 비용도 작다고 주장하지 않는다. 기존 row copy 방식과 검증된 immutable
pre-staged data에 대한 원자 visibility 전환을 비교할 수 있으나 후자는 저장/FK·read filter·cleanup/인계의 별도 설계다.
실제 대형 결과·Index·query plan·lock 시간/실패 복구를 측정하기 전 어느 방식을 채택했다고 하지 않는다.

## ACK·폐기·삭제 control

결과 발행/삭제 stale 폐기와 outbox를 같은 Tx로 기록하고 ACK Dispatcher가 commit 뒤 전송한다.
ackId/key·Run/job/payload·attempt·payload/result hash·generation·disposition은 재전송에서 그대로다.
동일 key 충돌은 내용 전체의 동일성을 확인하며 `ON CONFLICT DO NOTHING`만으로 다른 내용을 정상 ACK로 승인하지 않는다.
Core는 enqueue 전 binding과 stored ACK를 확인하는 publication 경로가 있으므로 key helper만 보고 전체 경로의 위반을 단정하지 않는다.
전송 성공 직후 crash도 같은 영속 ACK를 재전송하며 결과 재발행을 하지 않는다.

DISCARDED_STALE은 정본의 삭제 generation 폐기 조건에만 사용한다. old Run/attempt·integrity 실패를 일괄 이 disposition으로 ACK하지 않는다.
raw-only는 원본/해당 실행을 차단·무효화하되 기존 Revision/Analysis를 유지한다. Session 삭제는 종속 immutable closure를 삭제한다.
요청 순간 count/checklist는 관련 writer/lock의 일관된 범위로 고정하고, control replay에서 현재 live count로 바꾸지 않는다.
정상 data 접근 차단 뒤에도 정당한 request owner의 poll/replay·purge/ACK 제어를 보존한다.
COMPLETED/DELETED는 실제 부재 proof와 현재 claim/CAS가 필요하며 DB NULL·lease 만료·Compute cancel 수용만으로 선언하지 않는다.

근거: [Storage port](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/storage/raw/RawArtifactStorage.kt)·[upload](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/upload/UploadTradingImportArtifactService.kt)·[orphan service](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingRawOrphanCleanupService.kt)·[retention service](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingRawRetentionService.kt),
[Admission rows](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAdmissionRows.kt)·[StageStore](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[Publication](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[ACK rows](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAcknowledgementRows.kt),
[V7 순서](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V7__trading_result_stage_order.sql)·[V8 supplement](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql).
