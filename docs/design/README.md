# Trading Review 상세 설계 읽기 지도

이 문서는 업무별 설계 자료의 진입점이다. 제품 정본은 Context이며 Go 설계·기술 우선안·현재 구현·실행 증거를 구분한다.
**현재 작성/채택/검증 상태와 남은 조건**은 [설계 준비도](../../engineering/DESIGN_READINESS.md), 실제 코드 사실은 [구현 현황](../../engineering/IMPLEMENTATION_STATUS.md)을 따른다.
설계 문서 수나 PR merge·CI 성공을 업무 구현 준비/운영 수용 완료로 해석하지 않는다.

## 읽는 순서

1. Context의 관련 채택 ADR·제품/OpenAPI 정본과 변경 기능의 미채택 후보를 확인한다.
2. [아키텍처](../../ARCHITECTURE.md)·[Go 규칙](../architecture/11-go-design.md)·[입출력 경계](../architecture/28-usecase-api-boundaries.md)를 읽는다.
3. 아래 표에서 해당 업무의 Domain → Use Case/API → 저장/실행 자료 → 잔여 판정을 선택한다. 전체 문서를 매번 순서대로 읽을 필요는 없다.
4. 해당 자료가 연결하는 engineering 리뷰에서 고정 source/SHA·실제 검사·실패/미실행을 확인한다.
5. 관련 정책/기술/운영 조건을 [준비도 표](../../engineering/DESIGN_READINESS.md)에서 확인하고 명시한 다음 작업 범위를 정한다.

## 업무별 자료

| 업무 | Domain·Use Case/API | 저장/실행·잔여 판정 |
|---|---|---|
| Account/Book | [CreateAccount 격리 구현/범위](account-create-implementation.md)·[CreateBook 격리 구현/범위](book-create-implementation.md)·[ListAccounts 격리 구현/범위](account-list-implementation.md)·[Account 목록 HTTP 정책 적용](account-list-http-review.md)·[wire/consumer 계약](account-list-wire-contract.md)·[Go 목록 HTTP 검증](../../engineering/ACCOUNT_LIST_HTTP_VERIFICATION.md)·[Account 목록 실제 서비스 수용](../../engineering/ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)·[Book 목록 HTTP/권한 적용](book-list-http-review.md)·[Go Book admission/HTTP 검증](../../engineering/BOOK_LIST_HTTP_VERIFICATION.md)·[ListBooks 격리 구현/범위](book-list-implementation.md)·[metadata/Get/List 검증](../../engineering/BOOK_METADATA_VERIFICATION.md)·[metadata 정책 연결](../../engineering/BOOK_METADATA_POLICY_REVIEW.md)·[Domain](account-book-domain.md)·[Use Case8개](account-book-usecases/README.md)·[API 매핑](account-book-api-mapping.md)·[HTTP 후보](account-book-contract-draft.md) | [저장/Tx·인계](account-book-storage/README.md)·[판정표](account-book-decisions.md) |
| Import/Normalization | [Validate 접수 설계(ADR-099, 도메인·Use Case·Store 격리 구현)](import-validate-admission.md)·[도메인 검증](../../engineering/IMPORT_VALIDATE_NORMALIZATION_DOMAIN_VERIFICATION.md)·[접수 Use Case·Store 검증](../../engineering/IMPORT_VALIDATE_ADMISSION_VERIFICATION.md)·[HTTP·위임·Main 선택 검증](../../engineering/IMPORT_VALIDATE_HTTP_VERIFICATION.md)·[채택 요청 기록](../../engineering/IMPORT_VALIDATE_ADOPTION_REQUEST.md)·[Main 기술 수명 구현/검증](../../engineering/STARTUP_LIFECYCLE_VERIFICATION.md)·[startup/활성화 확정 정책](../adr/0007-capability-startup-and-activation.md)·[명시 pin config/bootstrap 준비](../architecture/36-import-bootstrap-preparation.md)·[검증/잔여 IRT](../../engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)·[runtime 연결 설계/IRT gate](import-pin-runtime-integration.md)·[source 준비도 리뷰](../../engineering/IMPORT_PIN_RUNTIME_READINESS_REVIEW.md)·[local installer 구현](../architecture/34-import-pin-installer.md)·[검증/잔여 IPI](../../engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md)·[설치·승인 확정 정책](import-pin-installation-policy.md)·[ADR-0005](../adr/0005-protected-import-pin-installation.md)·[전체 공급/provider 구현](../architecture/33-import-pin-provider.md)·[검증/잔여 범위](../../engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md)·[Native Create/Store 연결](../architecture/32-import-native-admission.md)·[격리 검증/잔여 IPC](../../engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)·[값/Native binding 구현](../architecture/31-import-pin-values.md)·[검증 범위](../../engineering/IMPORT_PIN_VALUES_VERIFICATION.md)·[확정 소비자 값/실패·replay 계약](import-pin-consumer-contract.md)·[source 재검토/IPC 수용 범위](../../engineering/IMPORT_PIN_CONSUMER_POLICY_REVIEW.md)·[Origin/archive SQL 격리 검증](../../experiments/importpinorigin/README.md)·[IPS별 실제 범위](../../engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)·[실제 UNKNOWN/원 fence](../../engineering/IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)·[Go identity 격리 구현](../../experiments/importpinidentity/README.md)·[검증 결과](../../engineering/IMPORT_PIN_IDENTITY_VERIFICATION.md)·[지원 후보/격리 구현 순서](import-pin-support-candidate.md)·[legacy inventory](import-pin-legacy-inventory.md)·[실행 관측](../../engineering/import-pin-readiness/README.md)·[공급 payload Schema/예산](import-pin-supply-contract.md)·[release 신뢰/검증](import-pin-release-verification.md)·[공급 계약 검증](../../engineering/IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md)·[출처 물리 관계/Tx](import-pin-physical-storage.md)·[artifact/terms 공급](import-pin-artifact-supply.md)·[저장 검토](../../engineering/IMPORT_PIN_STORAGE_REVIEW.md)·[원 출처/terms 저장·공급 계약](import-pin-provenance-storage.md)·[hash vector 검토](../../engineering/IMPORT_PIN_VECTOR_REVIEW.md)·[ADR-085 확정 정책 적용](import-pin-policy-adoption.md)·[manifest 파일 계약](import-pin-manifest.md)·[Compute/hash 대응](import-pin-compute-mapping.md)·[승인 provider/legacy 설계](import-pin-provider.md)·[재검토](../../engineering/IMPORT_PIN_PROVIDER_REVIEW.md)·[Create 접수/원 replay 구현](../architecture/30-import-creation-admission.md)·[PostgreSQL 검증](../../engineering/IMPORT_CREATION_VERIFICATION.md)·[CreateImportSession Domain](../architecture/29-import-session-creation-model.md)·[검증](../../engineering/IMPORT_SESSION_DOMAIN_VERIFICATION.md)·[착수/채택 정책](import-create-implementation.md)·[정책 연결](../../engineering/IMPORT_CREATION_POLICY_REVIEW.md)·[Domain](importing-domain/README.md)·[Use Case9개/API](importing-usecases/README.md)·[제품 후보](importing-contract-review.md)·[HTTP 후보](importing-http-contract-draft.md) | [저장/Tx](importing-storage/README.md)·[Worker](normalization-worker/README.md)·[Go Worker 인수 설계·구현 순서](normalization-worker/go-takeover-plan.md)·[Port/SQL](importing-persistence/README.md)·[판정표](importing-decisions.md) |
| Ledger | [Domain/모듈](ledger-domain/README.md)·[Use Case8개/API/발행 능력](ledger-usecases/README.md)·[계약 후보](ledger-contract-review.md) | 저장/Publication 책임은 Use Case/모듈 계약에서 확인. 실제 FK/원자 발행 SQL·물리 검증은 후속 |
| Normalization Worker | [원본 읽기 grant 격리 구현(S1)](../../engineering/NORMALIZATION_READ_GRANT_VERIFICATION.md)·[dispatch 제출 격리 구현(S2)](../../engineering/NORMALIZATION_DISPATCH_VERIFICATION.md)·[poll·grant 갱신·재시도 격리 구현(S3)](../../engineering/NORMALIZATION_POLL_VERIFICATION.md)·[결과 수신·staging·검증 격리 구현(S4)](../../engineering/NORMALIZATION_RESULT_VERIFICATION.md)·[Ledger 발행·ACK 격리 구현(S5)](../../engineering/NORMALIZATION_PUBLICATION_VERIFICATION.md)·[Worker 모드·정리(S6)](../../engineering/NORMALIZATION_WORKER_VERIFICATION.md)·[결과 V2 발행 설계](normalization-worker/result-v2-supplement.md)(1~7단계 반영)·[결과 크기 한도 로컬 측정](../../engineering/NORMALIZATION_RESULT_SIZE_VERIFICATION.md) | 기본 off인 Worker 모드. [로컬 서비스 E2E](https://github.com/refinvest-dev/integration/pull/93) 통과, 실패 경로 확인과 운영 전환은 후속 |
| Analysis | [첫 구현 단위·남은 결정](analysis-first-unit.md)·[F1 입력 생성 검증](../../engineering/ANALYSIS_INPUT_VERIFICATION.md)·[접수·Run 저장 검증](../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md)·[삭제의 Run 정리 검증](../../engineering/ANALYSIS_RUN_DELETION_VERIFICATION.md)·[Domain](analysis-domain/README.md)·[Use Case/API](analysis-usecases/README.md)·[제품 후보](analysis-contract-review.md)·[HTTP 후보](analysis-http-contract-draft.md) | [저장/Tx](analysis-storage/README.md)·[Worker](analysis-worker/README.md)·[Port/SQL](analysis-persistence/README.md)·[판정표](analysis-decisions.md) |
| 삭제·복합 재처리 Workflow | [Domain/Use Case12개](workflow/README.md)·[제품 후보](workflow-contract-review.md)·[HTTP/DTO](workflow-http-dto-review.md)·[OpenAPI](workflow-openapi-review.md)·[consumer](workflow-consumer-review.md) | [삭제 저장](workflow-deletion-storage/README.md)·[ImportSession 삭제 접수 검증](../../engineering/IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)·[위임의 상위 실행 대조](../../engineering/IMPORT_SESSION_DELETION_PARENT_VERIFICATION.md)·[ImportSession 삭제 Worker 검증](../../engineering/IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)·[ImportSession DELETE HTTP·Main 검증](../../engineering/IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)·[재처리 저장](workflow-reprocessing-storage/README.md)·[Port/SQL](workflow-persistence/README.md)·[통합 판정](workflow-decisions.md)·[WF-G01~08](workflow/review-and-acceptance.md) |

## 재처리 정책·receipt 상세

이 자료는 TradingRecord가 소유하는 재처리/receipt의 상세 설계이며 별도 업무 모듈·Workflow engine을 뜻하지 않는다.

| 범위 | 현재 읽을 자료 |
|---|---|
| 채택한 동작 원칙 | [ADR-080 연결/범위](workflow-policy-decisions.md)·[admission·No-Run/원 receipt](workflow-admission-contract.md) |
| 확정한 receipt 수명·삭제·key 차단 | admission 문서의 ADR-081 연결과 Context 정본. [receipt 저장 지도](workflow-receipt-storage/README.md)에서 후속 자료 선택 |
| 필드/근거·보호 key/codec·정리/복원 | receipt 저장 지도 안의 model/descriptor/witness/key·cleanup/restore 문서 |
| 물리 관계·SQL 우선안 | [관계/FK/index](workflow-receipt-storage/physical-model.md)·[SQL/잠금](workflow-receipt-storage/sql-and-lock-plan.md)·[미실행 수용](workflow-receipt-storage/physical-review-and-acceptance.md) |
| ADR-082 채택 입력 profile·wire 설계 | [현재 정책/적용 지도](workflow-request-profile.md)·[고정 wire/consumer 계약](workflow-request-wire-contract.md)·[과거 source 리뷰](workflow-request-profile-review.md)·[요청 예산 검토](workflow-request-budget-review.md)·[제품/물리 경계](workflow-receipt-storage/contract-boundaries.md) |
| 독립 기술 검증 | [격리 SQL 계획](workflow-receipt-storage/sql-verification-plan.md)·[실험 source](../../experiments/receiptstorage/README.md)·[실제 검증/한계](../../engineering/RECEIPT_STORAGE_SQL_SPIKE.md). 전체 업무/운영 수용과 구분 |

## 공통 구현 규약과 인계

| 주제 | 진입점 |
|---|---|
| Go 작성/분리 | [코딩 규약](../architecture/21-coding-conventions.md)·[package/file](../architecture/22-package-organization.md)·[예제](../architecture/07-recipes.md) |
| 저장/오류/값 | [Reader/Store](../architecture/23-reader-store-contracts.md)·[오류](../architecture/24-error-contracts.md)·[시간/NULL/JSON](../architecture/25-time-values-null.md)·[상태/테스트 표기](../architecture/26-test-reference-docs.md) |
| Tx/ID | [Snowflake state 확정 계약/수용](../architecture/35-snowflake-allocation-lifecycle.md)·[발급 구현/검증 범위](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)·[ADR-0006](../adr/0006-explicit-snowflake-state-provisioning.md)·[ADR-0001](../adr/0001-transaction-bound-capabilities.md)·[Tx-bound 조립](../architecture/14-transaction-bound-composition.md)·[ADR-0002](../adr/0002-durable-snowflake-allocation.md) |
| authority/ingress | [현재 인증 capability](owner-query-admission.md)·[두 GET HTTP 경계](owner-query-http.md)·[HTTP 검증/잔여 조건](../../engineering/OWNER_QUERY_HTTP_VERIFICATION.md)·[Member authority](../architecture/19-member-authority.md)·[위임/서명](../architecture/20-delegation-ingress.md)·[Core 후속 계획](../../engineering/CORE_AUTHORITY_IMPLEMENTATION_PLAN.md) |
| DB/운영 인계 | [migration 계획](../../engineering/MIGRATION_PLAN.md)·[DB 인계](../../engineering/DATABASE_HANDOVER.md)·[Core inventory](../../engineering/CORE_PERSISTENCE_INVENTORY.md)·[환경 인계 기록](../../engineering/ENVIRONMENT_HANDOVER_REVIEW.md) |

## 과거 기록과 문서 유지

`*_REVIEW.md`, 초기 [설계 재검토](../../engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md), source 고정 표는 작성 시점의 조사/진행 기록을 포함한다.
그 안의 ‘다음’·‘현재’·미병합 PR 표기를 최신 상태로 그대로 읽지 않는다. 현재 정책은 Context, 코드 사실은 구현 현황, 미결 조건은 준비도 표에서 확인한다.
새 기능 문서는 해당 업무 행과 모듈 README에서 연결한다. 상태 변화는 준비도/구현 현황의 해당 항목을 갱신하고 근거를 연결한다.
AGENTS/ARCHITECTURE에 매번 진행 문단을 누적하거나 이미 채택된 정책을 과거 미채택 기록 때문에 다시 승인받지 않는다.
