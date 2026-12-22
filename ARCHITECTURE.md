# Trading Review Go architecture

> **두 GET Main 연결:** 명시 owner-query TLS 모드와 실제 Core callback fixture 11개 수용의 범위는 [Main/서비스 검증](engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)을 따른다. 기본 health-only·Core 기본 proxy 비활성화와 운영 인계 gate는 유지한다.

> **Owner Query 보안 채택:** Context ADR-086은 두 metadata 단건 GET의 서비스 인증·RS256 위임·현재 authority·오류/키 운영 정책을 확정했다.
> [Go 적용 지도](docs/design/owner-query-auth-policy.md)를 먼저 읽는다. Core issuer/state·Go 인증 capability와 [두 GET HTTP Handler](engineering/OWNER_QUERY_HTTP_VERIFICATION.md)는 명시 준비/격리 검증했다. ADR-074 전체·목록/쓰기/Worker 권한, 실제 키/회원 초기화·HTTP/운영 수용은 별도다.

상태: 목표 설계와 기술 실행 기반 구현을 함께 관리한다. 승인된 방향과 미확정 선택을 구분한다. 폴더는 목표 소유권이며
실제 소비자가 없는 패키지는 생성하지 않는다. 제품 계약은 context ADR-072와 Trading Review 정본이다.

[현재 구현·잔여 gate](engineering/IMPLEMENTATION_STATUS.md)를 먼저 확인한다. [Account 목록 Main/snapshot 실제 수용](engineering/ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)과 [Book 목록 Go admission/HTTP 격리 구현](engineering/BOOK_LIST_HTTP_VERIFICATION.md)을 구분한다. Book은 모듈 capability만 준비하며 Main/Core route를 자동 활성화하지 않는다. [Account 목록 Main 조립](engineering/ACCOUNT_LIST_RUNTIME_VERIFICATION.md)은 모듈 root→internal composition을 거쳐 두 metadata route와 독립 선택하되 하나의 Gate/client/수명을 공유한다. 확정 규약·후보·설명 예제와
실제 구현/검증 상태는 [26번](docs/architecture/26-test-reference-docs.md)의 표기로 구분한다.

## 전체 흐름
```text
Web → Core (인증/CSRF/위임) → Go HTTP API → Application
                                                ├→ PostgreSQL: 상태/Dispatch/Outbox
                                                └→ Object Storage: Artifact
Go Worker → PostgreSQL: lease/claim/checkpoint
          → Python Compute: 제출/poll/result/ACK
          → Object Storage: 입력·결과/cleanup
미래: Core 진입 역할을 Gateway로 교체. 모듈 간 호출은 프로세스 내 Go 호출.
```

## 문서 지도

상태/남은 조건은 [설계 준비도](engineering/DESIGN_READINESS.md), 업무별 상세 자료는 [읽기 지도](docs/design/README.md), 실제 코드 사실은 [구현 현황](engineering/IMPLEMENTATION_STATUS.md)에서 확인한다.
아래는 공통 아키텍처/기술 자료다. 고정 source·과거 진행 기록을 현재 정책 채택/실행 성공으로 해석하지 않는다.

| 문서 | 내용 |
|---|---|
| [Import 전파 기록](engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md) | 이전 main/최신 candidate artifact·Core snapshot 리뷰·적용 범위 |
| [Use Case/API 경계안](docs/architecture/28-usecase-api-boundaries.md) | Command/Query/Result·req/res 책임과 설계 카드 형식 |
| [Go 설계](docs/architecture/11-go-design.md) | package·interface·zero value·오류·context·goroutine·stream |
| [Application Tx 흐름](engineering/APPLICATION_TX_FLOW_VERIFICATION.md) | withTx 명명·생성 callback/저장 검증 private 분리·기존 Tx/오류 계약 보존과 실제 회귀 |
| [작성 규칙](docs/architecture/21-coding-conventions.md) | New/Restore/validate·getter·전이·이벤트·계층별 공통화 |
| [Package 기준](docs/architecture/22-package-organization.md) | 역할별 Port·구현별 Adapter·파일/패키지 분리 판단 |
| [구조와 계층](docs/architecture/01-structure.md) | 폴더·허용 의존·모듈 조립 |
| [조립과 실행](docs/architecture/09-composition.md) | [ADR-0004](docs/adr/0004-explicit-module-composition.md) 명시적 DI·root/내부 composition·기능별 파일·객체/Tx 수명. [현재 적용/회귀](engineering/COMPOSITION_REFACTOR_VERIFICATION.md) |
| [기능 package](docs/adr/0008-feature-packages-within-a-module.md) | 모듈 안의 `<feature>/`와 자기 `internal`·import 방향. `tradingrecord`의 `deletion`·`normalization`·`importing`·`ownerread`·`account`·`book`과 `analysis`의 `deletion`·`input`에 적용 |
| [실행 기반](docs/architecture/16-runtime-foundation.md) | 현재 cmd/config/logging/DB/health/drain 구현·실행 방법 |
| [Import 생성 모델](docs/architecture/29-import-session-creation-model.md) | 신규 RECEIVED·typed pin·creation Snapshot·공유 timezone·미구현 경계 |
| [Import 원 출처/terms 계약](docs/design/import-pin-provenance-storage.md) | 논리 값·[물리 관계/Tx](docs/design/import-pin-physical-storage.md)·[artifact 공급](docs/design/import-pin-artifact-supply.md)·native/legacy·실제 수용 gate |
| [Import pin 정책 적용](docs/design/import-pin-policy-adoption.md) | Context ADR-085 신규 hash·초기 profile/terms·원 승인 출처·실제 수용 분리 |
| [Snowflake state lifecycle](docs/architecture/35-snowflake-allocation-lifecycle.md) | [ADR-0006](docs/adr/0006-explicit-snowflake-state-provisioning.md) 정상 Next/명시 준비 분리·오류/권한·reset/restore 한계. [정책 검토](engineering/SNOWFLAKE_LIFECYCLE_POLICY_REVIEW.md)·[구현 검증/잔여 범위](engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md) |
| [기능별 startup/활성화 정책](docs/adr/0007-capability-startup-and-activation.md) | 단일 설정/예산·소유 cleanup·readiness/요청 분리. [정책 검토](engineering/RUNTIME_ACTIVATION_POLICY_REVIEW.md)·[health-only Main 구현/검증](engineering/STARTUP_LIFECYCLE_VERIFICATION.md)·[Windows 비교/안전한 진단](engineering/WINDOWS_LISTENER_DIAGNOSTIC.md) |
| [Import pin runtime 연결](docs/design/import-pin-runtime-integration.md) | Main의 기술 수명은 구현. 실제 pin/권위/DB/ID·업무 handler/readiness/운영 연결은 후속 |
| [Import pin 명시 bootstrap 준비](docs/architecture/36-import-bootstrap-preparation.md) | 전용 typed config/.env·bounded parent/child 준비·root API 조립·borrowed pool 수명. [격리 검증/잔여 범위](engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md) |
| [Import pin local installer](docs/architecture/34-import-pin-installer.md) | Linux/Windows FD/handle 기준 접근·승인 record Schema/예산·exact verifier·명시적 조립. [검증/잔여 IPI](engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md) |
| [Import pin 설치·승인 정책](docs/adr/0005-protected-import-pin-installation.md) | [local 공급·exact 승인 record·실제 build/실패 정책](docs/design/import-pin-installation-policy.md) 확정. [검토/미구현 범위](engineering/IMPORT_PIN_INSTALLATION_POLICY_REVIEW.md) |
| [Import pin 공급 provider](docs/architecture/33-import-pin-provider.md) | 전체 Schema/예산/신뢰 검증·불변 policy 선택·명시적 준비 조립. [검증/잔여 범위](engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md) |
| [Native Import 접수/원 receipt](docs/architecture/32-import-native-admission.md) | 기존 Create/Store·Origin/archive 동일 Tx·준비 실패 replay-only. [검증/잔여 IPC](engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md) |
| [Import pin 값/Native binding](docs/architecture/31-import-pin-values.md) | immutable 값·selected metadata/Native identity 순수 검증. [실제 범위/잔여 IPC](engineering/IMPORT_PIN_VALUES_VERIFICATION.md) |
| [Import pin 소비자 계약](docs/design/import-pin-consumer-contract.md) | Go 내부 정책 확정. 준비/원 receipt 분리·동일 Tx·준비 실패 replay-only/miss rollback. [source 차이/미실행](engineering/IMPORT_PIN_CONSUMER_POLICY_REVIEW.md) |
| [Origin/archive SQL 실험](experiments/importpinorigin/README.md) | test-only PostgreSQL FK·원문/원자성·replay·shared GC 경합. [IPS별 실제 범위](engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)·[UNKNOWN/원 fence 후속](engineering/IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md) |
| [신규 pin Go identity 실험](experiments/importpinidentity/README.md) | bounded parse·scoped JCS·세 hash·공식 oracle/fuzz. runtime/provider 이식과 분리 |
| [Import 지원 후보/legacy](docs/design/import-pin-support-candidate.md) | source bridge/terms·실제 승인과의 차이·[로컬 read-only 조사](engineering/import-pin-readiness/README.md)·다음 Go identity 격리 구현 범위 |
| [Import 공급 payload/신뢰](docs/design/import-pin-supply-contract.md) | evidence/terms/release Schema·원 bytes/자원 예산·외부 trust/build/report·정적 fixture CI. 실제 지원 승인과 provider 격리 구현을 구분 |
| [Import manifest/Compute 대응](docs/design/import-pin-manifest.md) | envelope schema·예산/선택·원문 보존·지원 bridge/hash 차이·승인 gate |
| [Import 승인 provider/legacy](docs/design/import-pin-provider.md) | ADR-0003 불변 manifest·승인 근거·명시 legacy decoder·구현 전 schema/vector gate |
| [Import 접수/원 replay](docs/architecture/30-import-creation-admission.md) | in-process Application·Tx Store·pin codec·현재 Guard·동시성/rollback·필수 provider 경계 |
| [두 GET HTTP 경계](docs/design/owner-query-http.md) | TLS/strict header·인증 후 입력·명시 DTO/오류·W3C trace·읽기 취소. [실제 검증/잔여 조건](engineering/OWNER_QUERY_HTTP_VERIFICATION.md) |
| [인증된 Owner Query](docs/design/owner-query-admission.md) | jwt/v5·strict service/delegation·Core HTTPS authority·현재 DB Guard·명시 조립/소유 close. [실제 검증/잔여 조건](engineering/OWNER_QUERY_ADMISSION_VERIFICATION.md) |
| [Account/Book 조회](docs/architecture/17-account-book-owner-queries.md) | 실제 module binding·소유자/parent/tombstone snapshot·남은 정책 |
| [의존 규칙](docs/architecture/10-dependency-rules.md) | 허용 import·위반 예시·리뷰 기준 |
| [도메인과 계약](docs/architecture/02-domain-contracts.md) | Aggregate·Port·Facade·Publication |
| [저장 경계](docs/architecture/12-persistence-boundaries.md) | Aggregate·Store·쓰기 원자성 |
| [Reader/Store 계약](docs/architecture/23-reader-store-contracts.md) | 조회/변경·version·no-op·CAS·retry |
| [오류/메시지](docs/architecture/24-error-contracts.md) | 계층·발생 경로·안전한 변환·관측·panic/취소 |
| [시간/NULL/값](docs/architecture/25-time-values-null.md) | clock/precision·세 상태·decimal/JSON |
| [테스트/문서 상태](docs/architecture/26-test-reference-docs.md) | 실제 검사·표준 예제·상태/정본 구분 |
| [Guard와 잠금](docs/architecture/13-locking-publication.md) | 경합·count·queue lock 순서 후보 |
| [Core inventory](engineering/CORE_PERSISTENCE_INVENTORY.md) | 실제 migration·table·코드·테스트 대응 |
| [DB 인계](engineering/DATABASE_HANDOVER.md) | migration authority·기존 작업·복구 계획 |
| [트랜잭션](docs/architecture/03-transactions.md) | 대안 비교·필수 보장·결정 gate |
| [Tx 선택 ADR](docs/adr/0001-transaction-bound-capabilities.md) | Tx-bound 방향·수명·UNKNOWN/cleanup·DB retry |
| [Tx-bound 조립](docs/architecture/14-transaction-bound-composition.md) | 모듈 binding·소비자별 Tx 함수·공개 capability |
| [입력·queue Guard](docs/architecture/15-input-queue-guards.md) | Session/Artifact·불변 입력·claim/lease·하위 inventory |
| [인증과 API](docs/architecture/04-api-security.md) | 사용자 위임·소유권·오류·멱등성·trace |
| [실행 수명](docs/architecture/05-runtime.md) | timeout·deadline·취소·Compute·ACK |
| [삭제와 재처리](docs/architecture/06-lifecycle.md) | Guard·원자적 공개·정리 |
| [구현 예제](docs/architecture/07-recipes.md) | 계층을 연결하는 설명용 Go 예제 |
| [검증](docs/architecture/08-enforcement.md) | 테스트·아키텍처 CI·구현 gate |
| [이관](engineering/MIGRATION_PLAN.md) | 기존 DB·계약 전파·구현 단계 |

## 재검토 결과
1. 모듈 root의 공개 조립 API는 자기 internal/composition에 상세 연결을 위임하고 필요한 함수/capability를 반환한다.
   [ADR-0004](docs/adr/0004-explicit-module-composition.md)를 현재 tradingrecord에 적용했다. 공개 API·내부 연결·직접 import/회귀 범위는 [검증 기록](engineering/COMPOSITION_REFACTOR_VERIFICATION.md)을 따른다.
   module.go는 조립 진입점 관례이고 기능별 내부 파일을 기본으로 한다. 접근/계층 의존 통제와는 별개다.
   bootstrap은 내부 HTTP/Worker 패키지를 직접 연결하지 않는다.
2. 모듈 간 API는 작은 capability로 노출한다. 거대한 Facade 인터페이스 하나로 합치지 않는다.
3. Book latestRevision/latestAnalysis 포인터는 TradingRecord가 소유한다. Analysis 발행과
   pointer 변경은 공개 계약으로 같은 Tx에 참여한다. TradingRecord가 Analysis 저장소를 읽지 않는다.
4. Workflow 상태는 TradingRecord의 DeletionRequest/ReprocessingRun과 Analysis checkpoint에
   저장한다. 별도 Workflow 테이블·Aggregate·엔진은 만들지 않는다.
5. 삭제 Scope Guard는 초기 쓰기/발행부터 적용한다. 마지막 단계에 덧붙이지 않는다.
6. Tx-bound capability와 조립 전용 scope는 ADR-0001의 방향이다. production API/운영 설정은 포팅 검증한다.
7. DB migration은 모듈별 소유권과 서비스 전체 실행 순서를 모두 가진다.
8. 공개 HTTP와 Worker는 동일 application 규칙을 사용한다. Worker용 우회 저장 경로를 만들지 않는다.

## 설계 단계와 검증 상태

주요 업무의 Domain/Use Case/API·저장/Worker·Port/SQL·수용 계획은 작성돼 있다. 관련 정책 확정과 실제 구현/경합·운영 수용은 별도다.
[설계 준비도](engineering/DESIGN_READINESS.md)에서 정책/기술/운영 조건과 기능별 종료 근거를 확인한다.
아래 단계별 검토/실험 기록은 해당 보고서의 source/SHA·실행 범위로 읽는다. [1~3단계 리뷰](engineering/ARCHITECTURE_REVIEW.md)는 당시 발견 사항/검증을 보존한다.

## Go 재검토 결과

계층은 유지하되 Use Case interface를 일괄 생성하지 않는다. 실제 소비자 interface/함수 주입을
허용하고 provider contract 재사용과 consumer narrowing을 구분한다. Aggregate zero value·참조
복사·typed nil, Context와 Tx의 동시성 차이, 오류/stream ownership을 명시했다.
staging 조기 PERSISTED는 현행 계약상 금지다. 복합 재처리의 늦은 ACK/TTL 복구만 후속 계약 gate로 남긴다.

## 3단계 진행 상태

정적 source inventory, Aggregate/Store·publication 책임, Tx 비교/실험 명세, Guard 잠금 후보,
migration 인계와 복구 계획을 작성했다. 기존 Analysis/Reprocessing 영속 runtime 부재를 확인했다.
Tx 구현 방향은 ADR-0001로 기록했다. production API·최종 SQL은 실제 모델 포팅 검증이 남는다. staging 조기 PERSISTED는 현행
계약상 금지이며 복합 재처리의 TTL 이후 ACK 복구는 context 후속 계약 gate다.

## ACK 정책 초안 진행

context ADR-073에서 제한된 발행 판단 창과 custody protocol 대안을 검토 중이다.
채택 전에는 기존 계약을 적용하며 G04는 열린 상태다. [소스 대조와 후속 검증](engineering/REPROCESSING_ACK_REVIEW.md)을 참조한다.

## 첫 실행 검증

Go module과 격리된 [PostgreSQL Tx 실험](engineering/TRANSACTION_SPIKE.md)을 추가했다.
명시 scope와 Tx-bound capability의 원자성·수명 검사를 통과했다. production 모듈과 실제 Guard
SQL은 아직 없으며, Context 방식·전체 아키텍처·E2E 검증 완료로 해석하지 않는다.

## 모듈 조립과 Guard 후속 검증

[모듈·Scope Guard 실험](engineering/SCOPE_GUARD_SPIKE.md)에서 공개 contract만 소비하는
Workflow와 모듈 root binding을 컴파일하고, Account/Book 배타 fence의 삭제 대 발행·count·부분
purge 경합을 실제 PostgreSQL에서 확인했다. Session/Artifact/queue를 포함한 전체 production
잠금 규약, 물리 purge 완료와 G01/G02 최종 채택은 여전히 후속 gate다.

## 입력과 queue 후속 검증

[확장 실험](engineering/INPUT_QUEUE_SPIKE.md)에서 Session/Artifact parent·가용성·불변 Run 입력,
claim commit 후 업무 Tx 재진입·lease owner/attempt/expiry, 하위 inventory 경합을 검증했다.
표본 generation 배열·실행 상태·TTL은 정본 wire/상태 모델을 대신하지 않는다. 실제 제출·취소·
외부 purge와 전체 production SQL·환경별 장애 복구는 후속 gate다. Tx 구현 방향은 ADR-0001을 따른다.

## Tx 장애·재시도 결정

[후속 실험](engineering/TRANSACTION_RECOVERY_SPIKE.md)에서 실제 TCP commit/rollback 응답
유실·독립 cleanup deadline/panic·실제 deadlock/serialization 재시도를 검증했다. Tx-bound
capability를 [ADR-0001](docs/adr/0001-transaction-bound-capabilities.md)의 구현 방향으로 채택했다.
기술 선택과 production 구현·운영 검증 완료를 구분한다.

## 기술 실행 기반 구현

[16번 설계](docs/architecture/16-runtime-foundation.md)에 현재 API/Worker 진입점·config/JSON logging·
pool/Runner·운영 probe·제한된 drain과 handler join을 정의했다. 기존 실험은 production Runner를
소비하며 독립 transaction engine을 유지하지 않는다. Worker는 job 없는 standby다.
[검증 기록](engineering/RUNTIME_FOUNDATION_VERIFICATION.md)에 로컬 socket 실패와 CI를 구분한다.
G01은 기술 포팅까지 진행했으며 실제 모듈 binding/멱등 복구·G02~G06·배포 검증은 남아 있다.

## 첫 TradingRecord 조회 구현

[17번 설계](docs/architecture/17-account-book-owner-queries.md)에서 module.go의 실제 Tx binding과
Account/Book 단건 조회를 구현했다. 조회마다 READ COMMITTED 단일 statement로 owner/parent와
tombstone을 확인하며 일반 query를 FOR UPDATE로 바꾸지 않는다. domain에는 실제로 쓰는 access
policy만 두고 완전한 쓰기 Aggregate를 선제 구현하지 않았다. 공개 HTTP/인증·command·migration은
연결하지 않았다. [증거](engineering/ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md)는 integration catalog
관측과 격리 fixture/전체 테스트를 구분하며 archive·history 미확정과 G01~G06을 남긴다.

## 조회 계약·인계 검토

[18번 문서](docs/architecture/18-owner-query-contract-handover.md)는 미채택 ADR-074와 실제 Go
adapter 연결 순서를 분리한다. [조사 기록](engineering/OWNER_QUERY_HANDOVER_REVIEW.md)과
[증적](engineering/owner-query-handover-evidence.json)은 Core global migration 21개와 integration
public 장부 10개를 대조하며 history/checksum·baseline authority 미확정으로 적용을 보류한다.
현재 runtime/HTTP·archive 정책은 변경하지 않는다.

## Member authority/키 운영 후속

[19번 설계](docs/architecture/19-member-authority.md)와 [보고서](engineering/MEMBER_AUTHORITY_SPIKE.md)에
현재 Core Member/logout의 실제 한계, 별도 권위 상태와 판정 snapshot, 키 운영 보완안과 실제 Go TLS
client 실험을 기록했다. fixture inactive는 DB 철회 commit이나 signing key 검증을 뜻하지 않는다.
후속 [Core 권위 상태/판정·HTTP 준비](engineering/MEMBER_AUTHORITY_CORE_REVIEW.md)는 실제 PostgreSQL·Spring MVC 범위를 구현/검증했다. Go production 인증/authority 연결과 actual 회원 초기화·migration·키/TLS/운영 수용, 기존 baseline NO_GO는 별도다.

## 실제 서명과 admission 후속

[20번 설계](docs/architecture/20-delegation-ingress.md)에서 실제 서비스 credential·RS256 검증 결과만
TLS authority client로 전달하는 격리 경로를 추가했다. 변조/키·actor/시간/JSON 모호성·교체를 시험한다.
[검증 기록](engineering/DELEGATION_SIGNATURE_SPIKE.md)과 [Core 후속 계획](engineering/CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)은
테스트 issuer와 실제 Core/DB/배포를 구분한다. 후속 [실제 Kotlin issuer 호환](engineering/KOTLIN_DELEGATION_INTEROP.md)은 Core 발급 capability의 명시 준비와 선택 vector까지 검증했다. production authentication·현재 권위/HTTP는 아직 미연결이다.

## Account/Book 모델·durable ID 기반

[27번](docs/architecture/27-account-book-models.md)에 실제 생성/복원·불변식·snapshot 경계를,
[ADR-0002](docs/adr/0002-durable-snowflake-allocation.md)에 commit 후 반환하는 Snowflake 방향을 정의했다.
[검증](engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md)은 격리 schema만 사용한다. 현재 Scope 조회와 새 write 모델은
구분하며 Store/현재 Guard·멱등 접수·인증/HTTP·metadata seed/migration 인계는 후속이다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 지도](docs/design/workflow-receipt-storage/README.md)와 [현재 준비도](engineering/DESIGN_READINESS.md)를 따른다. 정책 확정과 실제 cleanup/부재/복원 수용은 별개다.

## Receipt 필드·근거·key 보호 후속

[receipt 저장 지도](docs/design/workflow-receipt-storage/README.md)의 필드/witness/key/codec 자료를 선택한다. 새 보안/업무 구현 완료를 뜻하지 않는다.

## Receipt 물리 관계·SQL 우선안

[물리 후보/SQL 자료](docs/design/workflow-receipt-storage/README.md)와 [기술 검증 조건](engineering/DESIGN_READINESS.md)을 따른다. [격리 SQL 실험 기록](engineering/RECEIPT_STORAGE_SQL_SPIKE.md)은 선택한 synthetic 성질을 실제 PostgreSQL에서 검증했다. 물리 후보의 전체 업무/운영 DDL 검증은 남아 있다.

## ADR-082 source 리뷰·기술 검증 범위

[ADR-082 적용 지도](docs/design/workflow-request-profile.md)를 따른다. 신규 입력 원칙·상한·encoding/오류 정책은 채택됐으며 과거 미채택 기록으로 재승인하지 않는다.
[wire/consumer 적용 지도](docs/design/workflow-request-wire-contract.md)의 endpoint 고정 profile·오류/원문 중계·Request* 설계는 확정됐다. [격리 SQL 실험](engineering/RECEIPT_STORAGE_SQL_SPIKE.md)은 명시한 기술 범위로 수행했다. 실제 consumer/HTTP·메모리/업무 수용·나머지 물리/운영 조건과 구분한다.

## ADR-082 요청 예산·경계 검토

[요청 예산 검토](docs/design/workflow-request-budget-review.md)를 따른다. 문자/byte/개수/depth 측정은 실제 HTTP/메모리·업무 수용이 아니다.
