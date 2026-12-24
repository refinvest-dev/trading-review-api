# Trading Review 설계 준비도·남은 조건

> **두 GET Main 연결:** 명시 owner-query TLS 모드와 실제 Core callback fixture 11개 수용의 범위는 [Main/서비스 검증](OWNER_QUERY_RUNTIME_VERIFICATION.md)을 따른다. 기본 health-only·Core 기본 proxy 비활성화와 운영 인계 gate는 유지한다.

> **Owner Query 보안 채택:** Context ADR-086은 두 metadata 단건 GET의 서비스 인증·RS256 위임·현재 authority·오류/키 운영 정책을 확정했다.
> [Go 적용 지도](../docs/design/owner-query-auth-policy.md)를 먼저 읽는다. Core issuer/state·Go 인증 capability와 [HTTP Handler](OWNER_QUERY_HTTP_VERIFICATION.md)는 명시 준비/격리 검증했다. Go Main/Core proxy·서비스 fixture는 명시 범위에서 수용했다. Core 일반 Main/fleet의 후속 한정 수용은 아래 기록을 따른다. 운영 수용과 ADR-074 전체·목록/쓰기/Worker는 별도다.

기준일:2026-12-20. 2026-12-20에는 ImportSession 삭제 행만 갱신했다. 2026-12-14~18의 병합(Go #212~#238, Context #111·#112, Core #200·#201·#203·#204, integration #91·#92)은 Book·Account 삭제, Raw-only 삭제, Import/Normalization(검증 접수) 행에 반영했다. 다른 행은 각 행의 검증 기록 시점을 따르며 이 날짜에 다시 확인했다는 뜻이 아니다. **주요 업무의 상세 설계와 source 대조/리뷰는 작성돼 있다. 현재는 관련 정책·계약 확정과 실제 구현 전 검증을 구분해 진행하는 단계다.**
이 표는 Go의 상태 요약이며 제품 정책 정본이 아니다. Context의 채택 상태가 우선한다. 자료 경로는 [업무 지도](../docs/design/README.md), 코드 사실은 [구현 현황](IMPLEMENTATION_STATUS.md)을 따른다.

Account 목록의 [ADR-087 HTTP/위임 적용](../docs/design/account-list-http-review.md)은 AL-P01~04가 채택됐다. 기존 audience·목록 전용 scope/operation·query/가시성/응답 상한을 확정했으며 [wire/consumer schema](../docs/design/account-list-wire-contract.md)는 정적으로 반영했다. [Go capability 검증](ACCOUNT_LIST_HTTP_VERIFICATION.md)의 profile/authority binding·HTTP/DTO·PostgreSQL은 격리 구현했고 Core issuer/authority·bounded decoder/proxy와 [양쪽 Main 선택/수명](ACCOUNT_LIST_RUNTIME_VERIFICATION.md)은 구현했다. [일반 Main16개·snapshot8개 실제 수용](ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)을 각각 연결했다. 실제 Web UI·전체 AL-A·성능/운영은 별도다. 과거 DRAFT로 정책을 재승인하지 않는다.

## 상태를 읽는 세 축

| 축 | 확인할 것 |
|---|---|
| 작성 | Domain·Use Case/API·저장/실행·기존 source 차이·수용 계획이 문서에 있는가 |
| 결정 | 제품 정책 채택·Go 기술 방향·권고/미채택 후보 중 무엇인가 |
| 검증 | 정적 schema/문서 검사·순수 함수/DTO 관측·격리 기술 테스트·실제 업무/운영 중 어느 범위의 증거인가 |

작성됨은 정책 채택/업무 구현/운영 수용 완료가 아니다. 일부 기반 코드/기술 실험이 있다고 전체 업무 검증이 완료된 것도 아니다.
정해진 전체 분모/완료 기준이 없는 상태에서 문서 개수로 완료율을 산정하지 않는다.

## 업무별 현재 상태

| 업무 | 문서 작성 범위 | 결정/남은 조건 |
|---|---|---|
| 공통 agent/아키텍처 | 계층/패키지·Domain·C/Q/Result·DTO·Reader/Store·오류/값/ID·Tx·Git/검증 규칙 작성. [조립 ADR-0004](../docs/adr/0004-explicit-module-composition.md) 확정·[검토](COMPOSITION_POLICY_REVIEW.md). [기능 package ADR-0008](../docs/adr/0008-feature-packages-within-a-module.md)은 `tradingrecord`의 `deletion`·`normalization`·`importing`·`ownerread`·`account`·`book`·`analysisadmission`·`analysisaccess`와 `analysis`의 `deletion`·`input`·`admission`·`runquery`·`ownerhttp`·`preparation`에 적용, 추가 확대는 판단 후 | 서비스/모듈 방향 유지. [Account/Book 구조 회귀](ACCOUNT_CREATION_VERIFICATION.md#구조-리팩터링-회귀-검증) 수행. 다른 코드·아키텍처/수명/경합 검증은 변경 범위별 수행. 현재 tradingrecord root→internal/composition 이전·직접 import 사례/기존 회귀는 [검증 기록](COMPOSITION_REFACTOR_VERIFICATION.md). 실제 HTTP/provider/운영은 별도 |
| Application Tx 읽기 단위 | [21번 규칙](../docs/architecture/21-coding-conventions.md#application의-tx-이름과-읽기-단위)·withTx 명명·긴 생성 처리 private 분리 | [실제 회귀/한계](APPLICATION_TX_FLOW_VERIFICATION.md). Tx 메커니즘·공개/저장 계약 유지. 실제 provider/HTTP/운영과 별도 |
| Account/Book | Domain·Use Case8개·API/HTTP 후보·저장/Tx·인계·판정표 작성. [CreateAccount 범위](../docs/design/account-create-implementation.md)·[Application/DB 격리 구현·검증](ACCOUNT_CREATION_VERIFICATION.md) | ADR-074/075·metadata/실제 authority·HTTP·전체 writer/UNKNOWN 복구·기존 DB 인계. Account/Book Store·Guard·멱등 생성은 검증한 격리 범위만 구현. [CreateBook 검증](BOOK_CREATION_VERIFICATION.md)의 parent 시각 제약 제거·SQL 경합 수행; HTTP/권위·전체 writer/운영 조건은 남음. [ListAccounts Reader/페이지·동일 snapshot](ACCOUNT_LIST_VERIFICATION.md) 격리 구현/실제 PostgreSQL 검증; HTTP·authority·성능/운영 조건은 별도. [Book metadata/GetBook·ListBooks](BOOK_METADATA_VERIFICATION.md)는 ADR-083에 따라 격리 구현·SQL/snapshot/생성 경계 검증; 실제 authority·HTTP/Core consumer·성능/운영 조건은 별도 |
| Import pin 정책 확정 | [ADR-085 적용](../docs/design/import-pin-policy-adoption.md)으로 hash projection/JCS·초기 단계·terms 사전 고정·원 출처/실패 채택 | 정책 재승인 단계가 아님. [신규 vector/독립 검증](IMPORT_PIN_VECTOR_REVIEW.md)·[원 출처/terms 논리 계약](../docs/design/import-pin-provenance-storage.md)은 작성. [물리 관계/Tx 우선안](../docs/design/import-pin-physical-storage.md)·[artifact 공급 경계](../docs/design/import-pin-artifact-supply.md)는 작성. 실제 FK/SQL·실제 artifact/trust/build/report 공급·legacy DB inventory/consumer 수용은 [미실행](IMPORT_PIN_STORAGE_REVIEW.md) |
| Import pin 공급 계약 | [payload Schema/예산](../docs/design/import-pin-supply-contract.md)·[release 외부 신뢰/검증](../docs/design/import-pin-release-verification.md) 고정 | [합성 fixture/정적 회귀](IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md) 수행. Go 전체 공급 검증/provider는 아래 행에서 격리 구현. 실제 승인 artifact·측정 실행물/지원 report·DB/legacy/운영 수용은 미실행 |
| Import pin 설치/승인 | [ADR-0005](../docs/adr/0005-protected-import-pin-installation.md)·[설치 정책](../docs/design/import-pin-installation-policy.md) 확정. local read-only 공급·exact 승인 record/예산·실제 build·receipt/실패/교체 경계 | [정책 검토](IMPORT_PIN_INSTALLATION_POLICY_REVIEW.md). installer/decoder/verifier는 아래 행에서 격리 구현. 실제 승인 공급/보호 설정·runtime/운영은 미실행 |
| Snowflake state 정책 | [ADR-0006](../docs/adr/0006-explicit-snowflake-state-provisioning.md)·[35번 계약](../docs/architecture/35-snowflake-allocation-lifecycle.md) 채택. Next 기존 row·missing ErrState·명시 초기화/seed 분리 | [정책 리뷰](SNOWFLAKE_LIFECYCLE_POLICY_REVIEW.md)·[구현 검증](SNOWFLAKE_ALLOCATION_VERIFICATION.md). 정상 Next INSERT 제거·명시 fixture·소비자 오류/replay, 실제 PostgreSQL commit 실패/rollback 확인. 실제 seed/권한/restore는 별도 |
| Import pin 명시 bootstrap 준비 | [36번](../docs/architecture/36-import-bootstrap-preparation.md). 전용 typed config/.env·유한 startup parent/child·root 조립·borrowed pool | [격리 검증](IMPORT_PIN_BOOTSTRAP_VERIFICATION.md). 준비 Context 종료/파일 이동 뒤 신규 Create/원 replay·현재 Guard, 실패 시 nil capability/borrowed pool 보존. 실제 Import Main/업무 HTTP/readiness는 미연결 |
| Startup/운영 활성화 정책 | [ADR-0007](../docs/adr/0007-capability-startup-and-activation.md) 채택. 단일 설정/유한 parent·소유 cleanup·미공개 실패·readiness/요청 권위 분리 | [정책 검토](RUNTIME_ACTIVATION_POLICY_REVIEW.md)·[health-only Main 구현/검증](STARTUP_LIFECYCLE_VERIFICATION.md). Settings 공유·단일 startup/pool/handler/listener·실패 정리 적용. [Windows 비교/진단](WINDOWS_LISTENER_DIAGNOSTIC.md)에서 변경 전 10014와 현재 Main listener/10014를 확인, 안전한 stage/OS 로그 추가. 유발 구성요소·실제 Import/운영 수용은 후속 |
| Import pin runtime gate | [확정 연결 정책/IRT-G01~05](../docs/design/import-pin-runtime-integration.md)·[초기 source 리뷰](IMPORT_PIN_RUNTIME_READINESS_REVIEW.md) | ADR-0006 정상 Next 및 위 전용 설정/준비는 격리 구현. 실제 승인/build/report·Context 보안 상세/권위·DB/registry/seed/권한/restore와 실제 Import Main/업무 HTTP/운영은 계속 열려 있음 |
| Import pin local installer | [34번 격리 구현](../docs/architecture/34-import-pin-installer.md). local SHA 파일·승인 Schema/strict decode·exact whole-set 비교·FD/handle 기준 no-follow 접근 | [1371 전체 pass·Windows junction/정리·IPI별 범위](IMPORT_PIN_INSTALLER_VERIFICATION.md). 실제 승인 권위/build/report·보호 설치·runtime/HTTP/운영은 별도 |
| Import pin 공급 provider | [33번 격리 구현](../docs/architecture/33-import-pin-provider.md). 전체 Schema/예산/참조 closure·모든 profile/actual terms·외부 build/report 검증, immutable 선택·명시적 root 준비 | [802 TR/1312 전체 pass·fuzz/정적 검사](IMPORT_PIN_PROVIDER_VERIFICATION.md). synthetic authority·전용 PostgreSQL Create 연결까지. 실제 승인 release/build/report·installer/env·HTTP/운영은 별도 |
| Import pin Go identity | [신규 N/R-only identity 격리 구현](../experiments/importpinidentity/README.md). 정본 oracle/UTF-16 canonical/세 hash·byte/depth/Unicode 검사 | [110 pass/94.7%·fuzz/architecture/build/vet](IMPORT_PIN_IDENTITY_VERIFICATION.md). runtime/provider·legacy/DB 연결은 별도. Origin SQL 후속은 다음 행/IPS별 검증 기록을 따름 |
| Import pin 값/Native binding | [31번 격리 구현](../docs/architecture/31-import-pin-values.md). PinnedValues/NativeOrigin/PreparedSelection·복사/원문·selected binding·모듈 내 N/R hash | [175 pass·fuzz·실제 IPC 범위](IMPORT_PIN_VALUES_VERIFICATION.md). 값의 초기 검증 기록. 후속 Create/Store 연결은 아래 Native 행을 따르며 실제 전체 Schema/trust/승인은 별도 |
| Native Import Create/Store | [32번 격리 연결](../docs/architecture/32-import-native-admission.md). PreparedSelection·원 receipt·Origin/archive 동일 Tx·Complete 원 binding·실패 replay-only | [716 pass/PG 66·실제 IPC별 범위](IMPORT_NATIVE_ADMISSION_VERIFICATION.md). Native in-process만 연결. 실제 승인 provider·migration/legacy·전체 Create TCP 장애·HTTP/운영은 별도 |
| Import pin 소비자 계약 | [Go 내부 계약 확정](../docs/design/import-pin-consumer-contract.md). 준비/읽기 값 분리·Insert/Complete binding·준비 실패 replay-only/miss rollback·오류 경계 | [정책 확정 당시 source/IPC 계획](IMPORT_PIN_CONSUMER_POLICY_REVIEW.md). 값 구현/현재 IPC별 상태는 위 항목을 따름. Native Store 격리 연결은 위 행을 따름. 실제 provider/운영 미연결 |
| Import pin Origin SQL | [test-only PostgreSQL 원자성/경합 실험](../experiments/importpinorigin/README.md), FK·bytes·rollback·원 receipt/GC 일부 검증 | [초기 42 pass·IPS](IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)·[후속 54 pass/실제 UNKNOWN 복구](IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md). retained fixture의 원 fence/조회 miss·deadline 검증. 실제 legacy/Compute/복원·수명/전체 writer·운영은 미검증. 후속 소비자 계약/다음 구현 범위는 위 항목 참조 |
| Import pin 지원 후보/inventory | [지원 후보·격리 구현 순서](../docs/design/import-pin-support-candidate.md)·[보호된 legacy 조사 절차](../docs/design/import-pin-legacy-inventory.md) 정리 | [source probe/기존 Compute 62개·read-only 로컬 집계/SQL guard 8개](import-pin-readiness/README.md) 수행. 승인 전체 catalog/build/report·실제 인계 target/행별 proof는 미확정. Go identity 격리 구현은 후속 행/검증 기록을 따름 |
| Import pin provider/legacy | [ADR-0003](../docs/adr/0003-manifest-backed-import-pins.md)·[공급/호환성 설계](../docs/design/import-pin-provider.md) 작성/채택 | 구조·identity·지원 승인과 decoder 미지원/손상 분리. [파일 schema/예산/선택](../docs/design/import-pin-manifest.md)·[실제 bridge/hash 대응](../docs/design/import-pin-compute-mapping.md)은 구체화했다. 정본 component/composite vector·공급 Schema는 고정/정적 검증했다. 실제 승인 evidence·legacy inventory·provider/decoder/운영 수용은 [후속 gate](../docs/design/import-pin-provider.md#구현-전-고정할-항목) |
| Import/Normalization | 전체 설계와 [ADR-084 Create 범위](../docs/design/import-create-implementation.md)·[생성 Domain](../docs/architecture/29-import-session-creation-model.md)·[접수/원 replay 구현](../docs/architecture/30-import-creation-admission.md) | Application·Tx Store·pin codec/조립·현재 Guard·동시성/rollback은 [격리 검증](IMPORT_CREATION_VERIFICATION.md). 실제 승인 registry/authority·전체 Restore·전체 writer/carrier/진짜 commit 장애·HTTP/운영은 후속이며 ADR-076 전체를 채택하지 않음. Validate 접수는 ADR-099 채택 뒤 [Go 접수 설계](../docs/design/import-validate-admission.md)를 작성했고 [순수 계산 도메인과 Core 실행 vector](IMPORT_VALIDATE_NORMALIZATION_DOMAIN_VERIFICATION.md)까지 구현했고 [접수 Use Case·접수 Store·Runner 조립](IMPORT_VALIDATE_ADMISSION_VERIFICATION.md)을 격리 구현했다(CI 통과(Linux, `-race`, 필수 PostgreSQL), Core의 실제 migration DB는 미확인). [내부 HTTP·위임·명시 Main 선택(기본 off)](IMPORT_VALIDATE_HTTP_VERIFICATION.md)도 격리 구현했다. Core Auth(PR #203)·중계(PR #204)와 [서비스 E2E](https://github.com/refinvest-dev/integration/pull/92)(로컬 Windows)를 연결했다. Normalization Worker는 [Go 인수 설계](../docs/design/normalization-worker/go-takeover-plan.md)의 S1~S6를 격리 구현했으며 운영 활성화 전이다. 선행 조건은 Core의 정규화 scheduler 분리 설정·전환 시 진행 중 Run과 원본 처리·grant 갱신 기한 해석의 context 확인. Retry는 미채택 |
| Book·Account 삭제 | [Book 삭제 Workflow](../docs/design/workflow-deletion-storage/book-admission.md)·[Account 삭제](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md) 설계. Go 접수·Worker 전 단계·내부 HTTP와 명시 Worker·API 모드를 격리 구현([Book](BOOK_DELETION_WORKER_RUNTIME.md)·[Account](ACCOUNT_DELETION_WORKER_RUNTIME.md)) | Core 중계와 실제 서비스 E2E 병합(Book: [core#191](https://github.com/refinvest-dev/core-api/pull/191)·[core#192](https://github.com/refinvest-dev/core-api/pull/192)·[integration#84](https://github.com/refinvest-dev/integration/pull/84), Account: [core#195](https://github.com/refinvest-dev/core-api/pull/195)·[core#196](https://github.com/refinvest-dev/core-api/pull/196)·[integration#87](https://github.com/refinvest-dev/integration/pull/87)). Analysis·재처리 Run이 있는 범위, 운영 spool·Core Worker 종료·인계, 대형 Book 비용은 후속 |
| Raw-only 삭제 | [격리 접수 Store](RAW_ARTIFACT_DELETION_ADMISSION_VERIFICATION.md)·[실행 Store](RAW_ARTIFACT_DELETION_EXECUTION_VERIFICATION.md)에서 lease·정규화 증거 저장을 검증했고, [사본](RAW_ARTIFACT_DELETION_COPIES_VERIFICATION.md)·[객체·키·완료](RAW_ARTIFACT_DELETION_OBJECTS_VERIFICATION.md)와 [명시 Worker 모드](RAW_ARTIFACT_DELETION_WORKER_RUNTIME.md)까지 격리 구현했다. | 상위 삭제의 증거 소비([Book·Account 완료까지 격리 검증](../docs/design/workflow-deletion-storage/raw-artifact-parent-dependency.md)). [내부 DELETE HTTP·Main 선택](RAW_ARTIFACT_DELETION_HTTP_VERIFICATION.md)은 단위 검증했고 PostgreSQL 통합은 CI 통과(Linux, `-race`, 필수 PostgreSQL, PR #231)했다. Member 잠금 함수·caller 권한은 Context의 [리뷰 후보](https://github.com/refinvest-dev/context/blob/7b76edadf09e0459a8212a7f6fbcca4c37b5ffae/docs/TRADING_REVIEW_RAW_DELETION_WIRE_DRAFT.md)로 기록됐고 Core Auth(PR #200)·Core 중계(PR #201)·[서비스 E2E](https://github.com/refinvest-dev/integration/blob/db189e74135185308f594e2bf087f3fc0cdc2849/docs/raw-artifact-deletion-main-e2e.md)(PR #91, 로컬 Windows 9개 시나리오)가 연결됐다. 후보 이름의 Context 채택, Auth DDL 운영 적용, E2E 미검증 항목(Ledger 보존·장애 주입·Worker 재시작), 운영 Storage 부재·단일 writer 전환·인계는 후속 |
| ImportSession 삭제 | ADR-100 채택 뒤 [접수 설계](../docs/design/workflow-deletion-storage/import-session-admission.md)·[실행과 겹치는 삭제](../docs/design/workflow-deletion-storage/import-session-execution.md)를 작성했다. 정리 순서·상위 대조·비용은 일회용 PostgreSQL에서 시험용 SQL로 확인했다. [접수·저장과 상위 접수의 위임](IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)·[상위 실행 대조](IMPORT_SESSION_DELETION_PARENT_VERIFICATION.md)·[Session Worker](IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)·[접수 HTTP·Main](IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)은 격리 구현했다. | Core Member 잠금 함수·caller 권한은 후보 SQL까지다(운영 설치와 Context 이름 기록 전). Revision 번호 재사용 정책. Core index(병합, 운영 적용은 미확인)·Raw-only 상위 범위·업로드 후보 복구·TTL 원본 규칙은 반영됐다. 접수의 [Core 중계](https://github.com/refinvest-dev/core-api/blob/939b8bafdf9aaa994dc493770b17f567aeaa02bc/engineering/IMPORT_SESSION_DELETE_RELAY.md)와 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/96720829e100274d6db1ba0e48d3e50168b700d6/docs/import-session-deletion-main-e2e.md)를 연결했다. E2E가 확인하지 않은 장애·경합, Worker의 규모 검증과 운영 인계는 남아 있다. |
| Normalization 원본 읽기 grant(S1) | [격리 구현·PostgreSQL 검증](NORMALIZATION_READ_GRANT_VERIFICATION.md) | 최대 크기·동시성 측정, drain·access log 확인 |
| Normalization dispatch 제출(S2) | [격리 구현·PostgreSQL 검증](NORMALIZATION_DISPATCH_VERIFICATION.md) | 실제 Compute의 실패·UNKNOWN 경로, 보류(HELD) 운영 해제 절차 검증, Retry 예산 운영 값, 모든 Core instance의 정규화 scheduler를 끈 뒤 활성화 |
| Normalization poll·grant 갱신·재시도(S3) | [격리 구현·PostgreSQL 검증](NORMALIZATION_POLL_VERIFICATION.md) | 실제 Compute의 grant 갱신·job 재시도·실패, grant 갱신의 원 key/body 보존 여부(NWR-A10) 결정, Retry 예산 운영 값, 모든 Core instance의 정규화 scheduler를 끈 뒤 활성화 |
| Normalization 결과 수신·독립 검증(S4) | [격리 구현·PostgreSQL 검증](NORMALIZATION_RESULT_VERIFICATION.md) | 최대 크기·동시 수신의 heap/disk 측정(NWR-A17), lease 값과 갱신 필요 여부, 모든 Core instance의 정규화 scheduler를 끈 뒤 활성화 |
| Normalization 결과 V2·보충 입력 | [설계안](../docs/design/normalization-worker/result-v2-supplement.md)의 1단계(제출할 수 없는 쌍을 선점하지 않음, PostgreSQL 검증), 2단계(Domain 계산), 3단계(수신 staging·행 대조, PostgreSQL 검증), 4단계(발행의 보충 입력 저장, PostgreSQL 검증), 5단계(Worker의 V2 선점, PostgreSQL 검증), 6단계(접수의 결과 쌍 설정, PostgreSQL 검증) 반영. 두 Session과 삭제(NV2-A13·A14)는 격리 PostgreSQL 검증. 7단계는 실제 Compute의 [V2 서비스 E2E](https://github.com/refinvest-dev/integration/blob/4df8754b2a55bbe163b111200f0caa4494f92c98/docs/normalization-worker-main-e2e.md#결과-v2와-v1-회귀) 통과(ReviewUnit 1개, 로컬). 최대 크기는 [로컬 측정](NORMALIZATION_RESULT_SIZE_VERIFICATION.md)(NV2-A16). 보충 행 한도 8 MiB로 ReviewUnit 상한은 V1·V2가 같음(9,844건) | 열린 결정, issue가 많고 통계가 없으면 제곱으로 늘어나는 issue 참조 검사(다른 일곱 개는 교체·재측정), ADR-104(Context 채택)의 켜기 조건 확인 뒤 선택 활성화 |
| Normalization Ledger 발행·ACK(S5) | [격리 구현·PostgreSQL 검증](NORMALIZATION_PUBLICATION_VERIFICATION.md) | 발행 Tx의 시간·lock 측정, 삭제와의 동시 실행·commit 불명 주입, 모든 Core instance의 정규화 scheduler를 끈 뒤 활성화 |
| Normalization Worker 모드·정리(S6) | [격리 구현·Main 통합 test](NORMALIZATION_WORKER_VERIFICATION.md), [로컬 서비스 E2E](https://github.com/refinvest-dev/integration/pull/93) | 서비스의 drain·재시작·실패 경로, core-api#206의 설정으로 모든 Core instance의 정규화 scheduler 끄기, 접수만 막는 수단·진행 중 Core Run·원본 인계, timeout·lease 측정 뒤 운영 활성화 |
| Ledger | 불변 Revision/Manifest·모듈 계약·Use Case8개/API/발행 능력·LP 후보 리뷰 작성 | ADR-077/LP01~05의 ID/createdAt/lineage·완전 read/evidence·실제 저장/발행 FK/SQL |
| Analysis | Domain·Use Case/API·HTTP 후보·저장/Tx·Worker·Port/SQL·통합 리뷰 작성. [첫 구현 단위·결정 조사](../docs/design/analysis-first-unit.md). F1(분석 입력 파일·`analysisInputHash`)은 [격리 구현](ANALYSIS_INPUT_VERIFICATION.md), Compute 입력 검증은 main `4da0c9a` 통과(2026-12-22, job API·Worker 경유는 미확인). ADR-102 접수·Run 저장은 [격리 구현](ANALYSIS_ADMISSION_VERIFICATION.md), 상태·목록 조회와 owner HTTP도 [격리 구현](ANALYSIS_HTTP_VERIFICATION.md)(2026-12-23, 미연결). 삭제의 Run 정리는 [발송한 적 없는 Run](ANALYSIS_RUN_DELETION_VERIFICATION.md)에 이어 [입력 파일·보낸 Run까지 격리 구현](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)(U4, 2026-12-24). D8(입력 artifact 저장·grant 교환·정리)·D9(준비 기한·lease·재시도 예산)는 [D8](../docs/design/analysis-worker/input-artifact-storage.md)·[D9](../docs/design/analysis-worker/preparation-deadline-and-leases.md) **설계 결정 문서를 작성**했다(제안이며 채택 아님). Context 질문 C1~C6은 ADR-105가 정했고, U1(입력 준비·저장·binding)은 [격리 구현](ANALYSIS_INPUT_STORE_VERIFICATION.md)했고(미연결), U2(입력 grant)도 [격리 구현](ANALYSIS_INPUT_GRANT_VERIFICATION.md)했다(설정 기본 꺼짐). U3(claim·lease·create 제출)는 [격리 구현](ANALYSIS_SUBMISSION_VERIFICATION.md)했다(2026-12-24). U5(명시 Worker 모드)는 [격리 구현·실제 Compute 확인](ANALYSIS_WORKER_VERIFICATION.md)(2026-12-24, 접수 비활성) | ADR-078/AP01~06의 admission/logical key·취소/public projection·정확 입력·private/실제 부재. Compute [job API·Worker 경유 확인](ANALYSIS_INPUT_VERIFICATION.md#f1-a04-compute-입력-검증), 고정 vector의 schema 이름; poll·결과(terminal 반영·grant 갱신·파일 유실 처리)와 결과 삭제, 접수의 Main 선택, `CREATE_HELD`·`DELETION_IDENTITY_CONFLICT` 운영 절차, lease·동시 처리·한도 기본값 확정, integration 서비스 E2E |
| Workflow | 삭제/재처리 Domain·WUC-01~12·저장/실행·Port/SQL·HTTP/DTO/consumer·WF/WR 수용 계획 작성 | ADR-080/081 범위는 채택. ADR-079 전체/child/private 수명·latest·권위/삭제 control 등은 미결 |
| 재처리 receipt/입력 profile | 원 request/decision·No-Run·필드/witness·수명/삭제·보호 key·물리 관계/SQL·예산 검토 작성 | ADR-081 수명·ADR-082 신규 입력 규칙/상한 채택, 고정 wire/registry·consumer 계약 설계 확정. 실제 consumer·Store/cleanup·SQL/HTTP 수용은 남음 |

## 이미 정해진 방향과 별도 후보

| 구분 | 기준과 상태 |
|---|---|
| 서비스 경계 | Context ADR-072 채택. Go API/Worker·tradingrecord/analysis·Python 계산·동일 PostgreSQL의 TR만 인계·Core TR writer 중단·초기 Core/향후 Gateway HTTP |
| Go 구현 규약 | Module First/nested internal·작은 consumer interface/함수·Domain/DTO 분리·Reader/Store·신규 Aggregate Snowflake/legacy 보존 유지 |
| Tx/ID 기술 | [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)의 Tx-bound 방향과 [ADR-0002](../docs/adr/0002-durable-snowflake-allocation.md)의 기존 기반/검증 범위를 따른다. 업무 조립·node/history/운영 인계는 후속 |
| 재처리 동작 원칙 | Context [ADR-080 정본](https://github.com/refinvest-dev/context/blob/15255530729434f2c203404c9d2614cfa397502b/docs/TRADING_REVIEW_REPROCESSING_POLICY.md) 채택. 기존 후보의 과거 미채택 표기로 취소하지 않음 |
| receipt 수명/삭제 | Context [ADR-081 정본](https://github.com/refinvest-dev/context/blob/15255530729434f2c203404c9d2614cfa397502b/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md) 확정. 저장/정리/복원 수용 완료와 별개 |
| 입력 검증 정책 | Context [ADR-082 정본](https://github.com/refinvest-dev/context/blob/a3b474524c5b17152f8463005dc08147bc374b11/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE.md) 채택. [Go 적용 지도](../docs/design/workflow-request-profile.md)의 신규 profile 범위·상한·압축/오류 구분을 따르고 기존/legacy는 보존. [wire/consumer 설계](../docs/design/workflow-request-wire-contract.md)는 확정, 실제 구현/수용은 별도 |
| 나머지 제품 후보 | ADR-073/074~079·LP/AP/IC/삭제 control의 관련 미채택 범위를 개별 정본에서 확인. 일부 원칙 채택을 전체 후보 채택으로 확대하지 않음 |

## 남은 조건 — 정책 결정

| 기존 분류/소유자 | 남은 결정 | 닫을 근거 |
|---|---|---|
| Account/Book·Import·Ledger·Analysis / ADR-074~078 | 해당 기능의 public/internal 의미·metadata·owner/authority·입력/취소/read/evidence·legacy | 선택한 업무 범위의 정본/후보 차이 결정과 API/DTO·수용 기준 |
| WF-G01/02 / ADR-079·080 | 채택한 원칙의 exact wire/profile·outputs/retry/원 admission 적용·accepted Session 보존 child | 관련 request/child binding·Compute 지원·consumer/legacy 계약. ADR-080 원칙은 재승인하지 않음 |
| WF-G04/05 / Context·Record/Analysis/Compute | Ledger-only latest/pair·private R2/A2 결과 창/custody·취소/실패·ACK 수명 | 해당 정책/버전 계약. ADR-081 public receipt 수명을 ADR-073 private 수명 대신 적용하지 않음 |
| WF-G06/07 / Context·Core/Go/Compute | Analytics remote fence/실제 부재·삭제 control/overlap/remediation·Member/쓰기 선형화 | 지원 기능별 authority/삭제/복구 계약·권한/consumer. Normalization proof를 Analytics로 복제하지 않음 |

## 남은 조건 — 기술 검증

| 기존 분류/소유자 | 남은 검증 | 닫을 증거 |
|---|---|---|
| 각 모듈 Store/PublicationStore / Go | 정확 Run/control/legacy FK·제약·같은 실제 Tx·claim/CAS/UNKNOWN·bounded stage/query | 실제 SQL/오류·부분 실패 rollback·원 receipt 복구와 관련 모듈 수용 |
| WFP/WF-G03/04 / Go | 모든 writer의 실제 row/암묵 FK/unique/trigger 잠금·private source/원자 공개 | 경합/삭제 우선권·EXPLAIN/heap·장애/재시작. 기술 우선안/문서 SQL만으로 닫지 않음 |
| receipt SQL / Go | [격리 실험](RECEIPT_STORAGE_SQL_SPIKE.md)의 profile SHARE·빈 key advisory·복합 FK·전환/해제/ABA·synthetic control 검증 수행 | 실제 Run/control FK·crypto/다중 key vector·전체 writer/lease·180일/UNKNOWN·streaming/EXPLAIN/heap·업무/운영 수용은 남음 |
| 입력/transport / Go·Core·Compute·Web | 확정 wire/consumer 계약의 원 JSON bytes/key·Config/hash·시각 DTO·byte/depth·오류/trace·replay/abort | [적용 지도](../docs/design/workflow-request-wire-contract.md)의 실제 Core relay/Go decoder/Web·Compute 왕복/메모리/HTTP·업무 검증. 정적68경계는 실제 수용이 아님 |
| runtime/정리 / Go·Compute·Storage | lease/checkpoint·ACK 멱등 재전송·late create/write·공유 자원·actual absence | 기능별 실제 부재/권한·Worker 재시작/종료·실제 삭제 완료 증거 |

## 남은 조건 — 운영 인계

| 기존 분류/소유자 | 남은 사실 | 닫을 증거 |
|---|---|---|
| E01/E02·WF-G08 / 운영·Core/Go | 대상 DB/history/checksum·TR 소유권·Core TR 모든 writer 중단 | 확정 target/권한·설치/legacy upgrade·원 작업/receipt/ID 보존·리허설·단일 writer 인계 |
| ID/키·복구 / 운영·Go | Snowflake node registry/legacy seed·key custody·backup/RPO/control coverage·restore quarantine | 실제 재기동/복구·원 ID/hash/삭제 차단 보존·키 회전/삭제 SLA 수용 |
| 계약/배포 / 각 consumer·integration | 최신 snapshot/marker·실제 ingress·전용 fixture/E2E·배포/부하 | 정확 revision별 sync·정상 인증/HTTP/DB/Compute 경로·실패/미실행 구분 |

## 다음 범위 선택

[Core 일반 Main16개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_MAIN_VERIFICATION.md)·[snapshot 교체/fleet13개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_ROTATION_VERIFICATION.md)를 후속 격리 수용했다. 같은 build의 trust 구성 세대 검증이며 실제 secret/회원/DB/단일 writer/운영 인계는 별도다. [Go 검증 기록](OWNER_QUERY_RUNTIME_VERIFICATION.md)의 시점별 범위를 따른다.

1. 제품 결정을 진행한다면 해당 기능의 미채택 후보·권고/보류·consumer 영향을 대상으로 한다. ADR-082 원칙/수치와 후속 wire/consumer 계약 설계는 완료됐으며 실제 구현/검증·다른 미결 정책을 구분한다.
2. 독립 기술 실험은 제품 미결 사항과 분리한다. receipt SQL 선택 범위는 격리 PostgreSQL에서 검증했고 실제 운영 Guard/모든 writer/업무 수용은 완료하지 않았다. 같은 실험을 반복하기보다 첫 기능에 필요한 남은 조건을 좁혀 적용한다.
3. 첫 업무 구현은 기능별 Domain/Use Case/API·오류/Guard/Tx·수용 기준과 명시한 구현 범위를 함께 정한다. 모든 서비스 후보를 한꺼번에 채택해야 하는 조건은 아니다.
4. 운영 적용은 target/history·단일 writer·key/ID/backup·consumer/E2E 증거로 별도 판정한다.

일반 ‘다음 작업’ 요청을 새 업무 구현/SQL 실행/운영 활성화로 자동 확대하지 않는다. 이미 승인된 구현 범위의 작은 함수마다 재승인을 요구하는 뜻도 아니다.
기존 [초기 설계 재검토](PRE_IMPLEMENTATION_DESIGN_REVIEW.md)·모듈 판정표·리뷰의 고정 SHA/당시 미채택 기록은 보존한다. 상태를 바꾸려면 관련 결정/실제 증거와 이 표의 해당 항목을 함께 갱신한다.

## Book 목록 HTTP 후속

[ADR-088 적용 지도](../docs/design/book-list-http-review.md)의 BL-P01~04와 wire/schema·오류·consumer 계약은 확정/정적 반영됐다. 내부 ListBooks Query/Reader는 기존 구현을 유지한다. [Book exact profile/admission/Handler](BOOK_LIST_HTTP_VERIFICATION.md)는 기존 Query/Reader·실제 TLS/PG에 격리 연결했다. Core #164의 issuer/authority/proxy에 이어 Go [독립 Main·공통 종료](BOOK_LIST_RUNTIME_VERIFICATION.md)를 연결했다. [Book 목록 실제 수용](BOOK_LIST_SERVICE_ACCEPTANCE.md)에서 서비스에서 검증한 범위와 남은 소비자·운영 조건을 추적한다.
