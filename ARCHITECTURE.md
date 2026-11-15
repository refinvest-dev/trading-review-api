# Trading Review Go architecture

상태: 목표 설계와 기술 실행 기반 구현을 함께 관리한다. 승인된 방향과 미확정 선택을 구분한다. 폴더는 목표 소유권이며
실제 소비자가 없는 패키지는 생성하지 않는다. 제품 계약은 context ADR-072와 Trading Review 정본이다.

[현재 구현·잔여 gate](engineering/IMPLEMENTATION_STATUS.md)를 먼저 확인한다. 확정 규약·후보·설명 예제와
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

현재 새 업무 구현은 설계 검토 단계다. [전체 순서](engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)와
[Account/Book Domain 카드](docs/design/account-book-domain.md)에서 정본·구현 사실·권장안을 구분한다.

| 문서 | 내용 |
|---|---|
| [Import Domain 카드](docs/design/importing-domain/README.md) | Session 소속 Artifact/Run·입력 pin·수명·source 차이 |
| [Import Use Case·API](docs/design/importing-usecases/README.md) | 9개 C/Q/Result·stream/접수/조회/삭제·DTO 매핑·정본 차이 |
| [Import 저장/Tx 검토](docs/design/importing-storage/README.md) | 소비자 Reader/Store·Admission/Publication·잠금/UNKNOWN·Object/ACK·ID/인계 |
| [Workflow admission 상세 계약](docs/design/workflow-admission-contract.md) | 원 descriptor/facts·No-Run422·현재 Guard·ADR-081 확정 수명/삭제·key 차단 |
| [Workflow ①~④ 통합 결정표](docs/design/workflow-policy-decisions.md) | ADR-080 동작 원칙 채택·구현 전 계약 확정/검증 경계 |
| [④ Workflow legacy source pin](docs/design/workflow-source-pin-policy-review.md) | 정상 부족·기술 오류·원 UNKNOWN 분리; versioned No-Run 거절 미채택 후보 |
| [③ Workflow 원 admission receipt](docs/design/workflow-receipt-policy-review.md) | 원 decision·현재 View·key별 audit·commit UNKNOWN/TTL; 미채택 |
| [② Workflow request/execution binding](docs/design/workflow-binding-policy-review.md) | same-key 요청 의미·cross-key 수렴·reason/audit·retry 자격; 미채택 |
| [① Workflow identity/hash 논의](docs/design/workflow-identity-policy-review.md) | Member owner·신규 표현 후보·legacy key/profile 보존; 미채택 |
| [Workflow consumer 통합 판정](docs/design/workflow-consumer-review.md)·[기록](engineering/WORKFLOW_CONSUMER_REVIEW.md) | 선언/실제 source·원 receipt/불명 pin·Web 오류/abort·parent/child projection·제품/실행 gate |
| [Workflow OpenAPI 후보](docs/design/workflow-openapi-review.md)·[기록](engineering/WORKFLOW_OPENAPI_REVIEW.md) | Context 4+4 operation·정적 schema/예제/변이·명시 Run/실패 receipt·consumer/legacy/미채택 gate |
| [Workflow HTTP/DTO 후보](docs/design/workflow-http-dto-review.md)·[리뷰](engineering/WORKFLOW_HTTP_DTO_REVIEW.md) | 기존 삭제 profile·재처리 registry/DTO·C/Q/Result·원 receipt/권위·schema 전 단계 |
| [Workflow Port/SQL](docs/design/workflow-persistence/README.md) | WFP-P01~19·typed receipt/오류·SQL/제약/전체 writer·기존 수용 |
| [Workflow 통합 판정](docs/design/workflow-decisions.md)·[리뷰](engineering/WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md) | WT-T01~08·WIR-R01~08·decision/ACK·late control·제품/증적 gate |
| [재처리 저장/Tx·실행 단계](docs/design/workflow-reprocessing-storage/README.md)·[리뷰](engineering/WORKFLOW_REPROCESSING_STORAGE_REVIEW.md) | WUC-05/08~12·child/private source·실패 receipt/최종 pair·lease/UNKNOWN/ACK·기존 수용 |
| [삭제 저장/Tx·checkpoint](docs/design/workflow-deletion-storage/README.md)·[리뷰](engineering/WORKFLOW_DELETION_STORAGE_REVIEW.md) | WUC-01~04·count/closure·같은 Tx/잠금 후보·실제 부재·control/remediation·source/미실행 |
| [Workflow Context 후보 연결](docs/design/workflow-contract-review.md)·[기록](engineering/WORKFLOW_CONTRACT_REVIEW.md) | ADR-079/WP01~04·WUC별 영향·WR/WF gate·현재 wire/미실행 구분 |
| [Workflow Domain/Use Case](docs/design/workflow/README.md)·[리뷰](engineering/WORKFLOW_DOMAIN_USECASE_REVIEW.md) | 모듈 소유 삭제/재처리 상태·WUC-01~12·count/actual absence·private pair/UNKNOWN·WF-G01~08 |
| [Analysis 통합 판정](docs/design/analysis-decisions.md)·[리뷰](engineering/ANALYSIS_INTEGRATED_DESIGN_REVIEW.md) | AT-T01~09·문서 불일치 수정·기존 계획/제품 후보/물리·운영 gate |
| [Analysis 저장 Port/SQL](docs/design/analysis-persistence/README.md) | APC-P01~15·receipt/CAS·snapshot·claim/intent·stage/ACK/control·FK/index·미실행 수용 |
| [Analysis Worker 명세](docs/design/analysis-worker/README.md) | AW01~11·원 key/receipt·grant/retry·수신/ACK·runtime 부재·drain/join |
| [Analysis 저장·Tx 설계](docs/design/analysis-storage/README.md) | Reader/Store·접수/입력 채택·lock/UNKNOWN·stage/발행/ACK·snapshot/근거 |
| [Analysis Use Case·API 매핑](docs/design/analysis-usecases/README.md) | public 8개·내부 발행 2개·C/Q/Result·AP 후보·입력 준비/수용 계획 |
| [Analysis Domain·모듈 경계](docs/design/analysis-domain/README.md) | Run/Config·불변 결과/selection·Record/Workflow·Lifecycle·Go 모델링 |
| [Ledger Use Case·API 매핑](docs/design/ledger-usecases/README.md) | 8개 카드·C/Q/Result·Query/발행 경계·req/res·LP 후보·수용 계획 |
| [Ledger Domain·모듈 계약](docs/design/ledger-domain/README.md) | 불변 Revision/Manifest·membership/근거·ReviewUnit/V2·조회/발행 공개 경계 |
| [Import 통합 판정](docs/design/importing-decisions.md) | 공통 lock/fence·seal·scope proof·UNKNOWN·제품/환경 잔여 조건 |
| [Import 저장 Port/SQL](docs/design/importing-persistence/README.md) | P01~P14 메서드/receipt·원자 단위·counter/CAS·lock/index·미실행 수용 |
| [Normalization Worker 검토](docs/design/normalization-worker/README.md) | 10개 실행 카드·lease/retry/UNKNOWN·grant/result/ACK·삭제/drain |
| [Import 전파 기록](engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md) | 이전 main/최신 candidate artifact·Core snapshot 리뷰·적용 범위 |
| [Use Case/API 경계안](docs/architecture/28-usecase-api-boundaries.md) | Command/Query/Result·req/res 책임과 설계 카드 형식 |
| [Account/Book Domain 카드](docs/design/account-book-domain.md) | Aggregate·필드·행동·lifecycle·기존 코드 차이·권장안 |
| [Account/Book Use Case 카드](docs/design/account-book-usecases/README.md) | 8개 C/Q·Result·Guard·멱등/Tx·오류/취소·수용 조건 |
| [Account/Book API 매핑](docs/design/account-book-api-mapping.md) | context 필드/중계 초안과 Go DTO/오류 mapper 책임·차이 |
| [Account/Book 저장 설계](docs/design/account-book-storage/README.md) | 소비자 Port·version/pointer·metadata/ID·잠금/replay·인계/수용 계획 |
| [Account/Book 결정 리뷰](docs/design/account-book-decisions.md) | 제품/기술 우선안·대안·채택 상태·환경 증적·다음 계약 작업 |
| [Account/Book 계약 초안](docs/design/account-book-contract-draft.md) | ADR-075·9개 operation·정적 사례와 선행 전파 의존성 |
| [Go 설계](docs/architecture/11-go-design.md) | package·interface·zero value·오류·context·goroutine·stream |
| [작성 규칙](docs/architecture/21-coding-conventions.md) | New/Restore/validate·getter·전이·이벤트·계층별 공통화 |
| [Package 기준](docs/architecture/22-package-organization.md) | 역할별 Port·구현별 Adapter·파일/패키지 분리 판단 |
| [구조와 계층](docs/architecture/01-structure.md) | 폴더·허용 의존·모듈 조립 |
| [조립과 실행](docs/architecture/09-composition.md) | 생성자·API/Worker handle·자원 수명 |
| [실행 기반](docs/architecture/16-runtime-foundation.md) | 현재 cmd/config/logging/DB/health/drain 구현·실행 방법 |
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
1. 모듈 조립은 공개 module.go가 내부 adapter를 생성해 공개 runtime handle을 반환한다.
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

| 단계 | 문서 상태 | 남은 gate |
|---|---|---|
| 1 서비스 경계 | context ADR-072 채택 | 신규 Core→Go wire·snapshot 전파·이관 증거 |
| 2 Go 구조·계층 | 기준 설계·기술 cmd/platform 구현·직접 import/HTTP 수명 검사 | 실제 업무 모듈·전체 import/수명 검사 |
| 3 저장·Tx·발행 | Tx-bound ADR·production Runner 포팅·모듈/Guard/queue·장애/retry fixture | 업무 binding/멱등 복구·전체 SQL/참여 경로·catalog/history·ACK TTL 계약 |
| 4~8 | 실행/lifecycle·wire 보안/API·예제·검증/이관·agent 라우팅 후속 정교화 | 관련 선행 gate 충족 |

단계 문서 작성 완료와 runtime 검증 완료를 구분한다. [1~3단계 리뷰](engineering/ARCHITECTURE_REVIEW.md)는
발견 사항·수정·남은 검증과 문서별 검토 범위를 기록한다.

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
새 policy/issuer/route/migration은 미구현이고 ADR-074·기존 baseline NO_GO는 유지한다.

## 실제 서명과 admission 후속

[20번 설계](docs/architecture/20-delegation-ingress.md)에서 실제 서비스 credential·RS256 검증 결과만
TLS authority client로 전달하는 격리 경로를 추가했다. 변조/키·actor/시간/JSON 모호성·교체를 시험한다.
[검증 기록](engineering/DELEGATION_SIGNATURE_SPIKE.md)과 [Core 후속 계획](engineering/CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)은
테스트 issuer와 실제 Core/DB/배포를 구분한다. production authentication은 아직 미연결이다.

## Account/Book 모델·durable ID 기반

[27번](docs/architecture/27-account-book-models.md)에 실제 생성/복원·불변식·snapshot 경계를,
[ADR-0002](docs/adr/0002-durable-snowflake-allocation.md)에 commit 후 반환하는 Snowflake 방향을 정의했다.
[검증](engineering/ACCOUNT_BOOK_MODEL_VERIFICATION.md)은 격리 schema만 사용한다. 현재 Scope 조회와 새 write 모델은
구분하며 Store/현재 Guard·멱등 접수·인증/HTTP·metadata seed/migration 인계는 후속이다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 상세](docs/design/workflow-receipt-storage/README.md)·[검토 기록](engineering/WORKFLOW_RECEIPT_STORAGE_REVIEW.md)에서
Record 소유 최소 원장/진단/차단·작은 Reader/Store 능력·key-first 예약 전환/해제·slot incarnation/claim/anchor CAS·bounded cleanup/restore를 읽는다.
채택된 Book 수명/P30D/control+P180D는 유지한다. 기존 namespace graph에 receipt mutation 참여를 보완했으며 parent 잠금 뒤 key를 추가하지 않는다.
기술 우선안/미실행 수용 계획이다. Context 정책/schema·업무 코드·SQL/DDL·cleanup·실제 경합/부재/복원·업무 구현 활성화를 추가한 것은 아니다.

## Receipt 필드·근거·key 보호 후속

[descriptor/decision](docs/design/workflow-receipt-storage/descriptor-and-decision.md)·[witness/진단](docs/design/workflow-receipt-storage/witness-and-diagnostics.md)에서
full request/Target/Config 경로·presence·원 decision·필수 근거 동수명과30일 진단 allowlist를 확인한다.
[key/control](docs/design/workflow-receipt-storage/key-and-control-protection.md)·[codec/legacy](docs/design/workflow-receipt-storage/legacy-and-codec.md)·[기록](engineering/WORKFLOW_RECEIPT_FIELDS_REVIEW.md)은
최소 key 보호 표현/쓰기 차단 정비 회전·root 독립 control·nested extension/값 동등성·정확 상한/이관 gate를 구체화한다.
ADR-080/081의 namespace/보존 기간은 유지한다. 기술 권고/미실행 계획이며 Context/schema·crypto/SQL·업무 구현/활성화는 추가하지 않았다.

## Receipt 물리 관계·SQL 우선안

[계약 경계](docs/design/workflow-receipt-storage/contract-boundaries.md)·[물리 모델](docs/design/workflow-receipt-storage/physical-model.md)·[SQL/잠금](docs/design/workflow-receipt-storage/sql-and-lock-plan.md)에서
Context ADR-082 미채택 후보와 여섯 relation·FK/unique/index·profile SHARE→namespace advisory fence→slot/Guard/control·CAS/해제를 읽는다.
[수용 계획](docs/design/workflow-receipt-storage/physical-review-and-acceptance.md)·[기록](engineering/WORKFLOW_RECEIPT_PHYSICAL_REVIEW.md)은 실제 FK/권한/이력·전체 writer/복원 gate를 구분한다.
현재 API/hash·ADR-080/081은 유지한다. 후보 수치/closed nested/시각 비교 채택·SQL 실행/DDL·업무 코드/운영 활성화는 수행하지 않았다.

## ADR-082 source 리뷰·기술 검증 범위

[채택 범위 리뷰](docs/design/workflow-request-profile-review.md)·[기록](engineering/WORKFLOW_REQUEST_PROFILE_REVIEW.md)을 먼저 읽는다.
Config hash/DTO의 실제 표기 변화 때문에 기존 동일 instant 자동 동등화 권고를 수정했다. canonical 입력 표기 수정·구조 원칙 권고·정확 수치 보류를 구분하며 ADR-082는 아직 미채택이다.
[격리 SQL 계획](docs/design/workflow-receipt-storage/sql-verification-plan.md)은 향후 기술 실험 범위만 제안한다. 이번에는 source/fixture 기반 순수 함수·DTO 관측과 문서 작업만 수행했다.
새 SQL/DDL/업무 코드·정책 채택/운영 활성화는 없고 ADR-080/081·legacy hash/key·원 receipt를 유지한다.

## ADR-082 요청 예산·경계 검토

[예산 검토](docs/design/workflow-request-budget-review.md)·[기록](engineering/WORKFLOW_REQUEST_BUDGET_REVIEW.md)을 읽는다.
200자/UTF8 bytes·map 개수·wire body/depth는 별도 조건이다. 기존 schema/synthetic JSON 측정은 실제 caller/HTTP/decoder 메모리·업무 수용이 아니다.
ADR-082 채택은 명시 결정 대기이며 정확 수치는 후보다. 새 업무/SQL·codec/runtime·운영 활성화 없이 ADR-080/081·legacy/hash/key를 유지한다.
