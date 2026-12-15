# Trading Review Go — agent instructions

> **두 GET Main 연결:** 명시 owner-query TLS 모드와 실제 Core callback fixture 11개 수용의 범위는 [Main/서비스 검증](engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)을 따른다. 일반 Core Main·snapshot 교체/fleet 후속 증거도 같은 기록에서 확인한다. 기본 health-only·Core 기본 proxy 비활성화와 운영 인계 gate는 유지한다.

> **Owner Query 보안 채택:** Context ADR-086은 두 metadata 단건 GET의 서비스 인증·RS256 위임·현재 authority·오류/키 운영 정책을 확정했다.
> [Go 적용 지도](docs/design/owner-query-auth-policy.md)를 먼저 읽는다. Core issuer/state·Go 인증 capability와 [두 GET HTTP Handler](engineering/OWNER_QUERY_HTTP_VERIFICATION.md)는 명시 준비/격리 검증했다. ADR-074 전체·목록/쓰기/Worker 권한, 실제 키/회원 초기화·미이관 operation의 HTTP/운영 수용은 별도다.

Account 목록의 [ADR-087 채택 적용](docs/design/account-list-http-review.md)은 기존 audience·목록 전용 scope/operation, query/가시성·응답/오류·상한을 확정했다. 단건 read scope/flag를 상속하지 않으며 [wire/consumer 계약](docs/design/account-list-wire-contract.md)은 정적으로 반영했다. [Go 목록 capability 검증](engineering/ACCOUNT_LIST_HTTP_VERIFICATION.md)에 typed profile·별도 caller 권한·strict query/DTO·실제 PostgreSQL 연결을 기록했다. [목록 Main 조립](engineering/ACCOUNT_LIST_RUNTIME_VERIFICATION.md)에서 독립 선택과 공통 Gate/소유 drain을 연결했다. [실제 Main16개·snapshot8개](engineering/ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)는 별도 수용했다. 실제 Web UI·전체 AL-A/운영은 남아 있다. [Book 목록 ADR-088 적용](docs/design/book-list-http-review.md)의 [Go admission/HTTP capability](engineering/BOOK_LIST_HTTP_VERIFICATION.md)는 기존 ListBooks/실제 PG에 격리 연결했다. Core #164가 전용 issuer/authority/proxy를 제공하며 Go [Main 독립 선택·공통 종료](engineering/BOOK_LIST_RUNTIME_VERIFICATION.md)를 연결했다. [Book 목록 실제 수용](engineering/BOOK_LIST_SERVICE_ACCEPTANCE.md)에서 E2E와 남은 소비자·운영 범위를 확인한다. 과거 DRAFT로 정책을 재승인하지 않는다.

이 저장소는 독립 Trading Review Go API/Worker를 소유한다. 제품 정본은 `../../context`,
실행 조합·E2E는 `../../integration`이다. sibling checkout을 runtime dependency나 submodule로 넣지 않는다.

## 읽기 순서와 문서 소유권
1. 이 문서, `docs/GIT_WORKFLOW.md`, `ARCHITECTURE.md`, context `docs/DECISIONS.md`의 ADR-072.
2. context `docs/TRADING_REVIEW_SERVICE_BOUNDARY.md`, `docs/DOMAIN.md` 및 해당 TRADING_* 정본.
3. Go 설계는 `docs/architecture/11-go-design.md`, 코드 형식은 `21-coding-conventions.md`,
   package/file 분리는 `22-package-organization.md`, 상세 예제는 `07-recipes.md`를 읽는다.
   후자의 파일도 모두 `docs/architecture/` 아래에 있다.
4. Tx 작업은 [ADR-0001](docs/adr/0001-transaction-bound-capabilities.md)을 먼저 읽는다.
5. 실행 기반은 `docs/architecture/16-runtime-foundation.md`와 `engineering/RUNTIME_FOUNDATION_VERIFICATION.md`.
6. Account/Book 조회는 `docs/architecture/17-account-book-owner-queries.md`와 해당 검증 기록.
7. 오류/메시지는 `24-error-contracts.md`, 시간/NULL은 `25-time-values-null.md`,
   테스트/표준 예제는 `26-test-reference-docs.md`를 읽는다(모두 `docs/architecture/`).
8. 현재 구현은 [IMPLEMENTATION_STATUS.md](engineering/IMPLEMENTATION_STATUS.md)와 source/증적을 확인한다.
   변경에 해당하는 문서와 `engineering/MIGRATION_PLAN.md`를 함께 읽는다.

제품 불변식·공개 계약 변경은 context에서 먼저 한다. Go 구현 규칙은 이 저장소에서 관리한다.
제품 context는 sibling checkout으로 읽는다. [신규 pin oracle](experiments/importpinidentity/testdata/README.md)의 고정 JSON snapshot을 사용한다. 값/Native binding의 격리 구현 범위는 해당 구현 기록을 따른다.
전체 계약/문서 snapshot 동기화나 CONTEXT_REVISION 체계의 검사 성공으로 확대하지 않는다. ADR-071은 초안이며 구현 요구사항이 아니다.

## 현재 작업 단계: 설계 검토와 명시 범위의 격리 구현

새 업무 구현 전에 해당 기능의 Domain·Use Case·C/Q/Result·API req/res·저장/Guard/Tx·오류/멱등성·수용 기준을 확인한다.
[현재 설계 준비도](engineering/DESIGN_READINESS.md)와 [업무별 읽기 지도](docs/design/README.md)에서 필요한 모듈만 선택하고,
실제 코드 상태는 [IMPLEMENTATION_STATUS](engineering/IMPLEMENTATION_STATUS.md)로 확인한다.
초기 [설계 재검토](engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)와 개별 리뷰의 과거 상태/SHA는 당시 조사 범위로 읽는다.
제품 정본/채택 상태는 Context가 우선하며 Go가 미채택 wire/enum/hash·정책을 독자 활성화하지 않는다.
설계 검토와 명시 범위의 격리 구현을 구분한다. CreateAccount·CreateBook·ListAccounts와 Book metadata/GetBook·ListBooks의 격리 구현 경계는 각 [Account](engineering/ACCOUNT_CREATION_VERIFICATION.md)·[Book 생성](engineering/BOOK_CREATION_VERIFICATION.md)·[Account 목록](engineering/ACCOUNT_LIST_VERIFICATION.md)·[Book metadata 검증](engineering/BOOK_METADATA_VERIFICATION.md)을 따른다.
일반 ‘다음 작업’만으로 다른 업무·HTTP 연결·운영 인계로 범위를 확대하지 않는다.
명시한 구현 범위 안의 작은 함수마다 추가 승인을 요구하는 규칙은 아니다.
문서/상태 변화는 지도·준비도·구현 현황의 해당 항목과 실제 증거를 갱신한다. 이 파일에 단계별 진행 문단을 계속 누적하지 않는다.

CreateImportSession의 pin/원 replay·scalar 100·ACTIVE parent·Tx 보장은 Context ADR-084로 채택됐다. [범위/잔여 조건](docs/design/import-create-implementation.md)과 [정책 연결](engineering/IMPORT_CREATION_POLICY_REVIEW.md)을 따르고 과거 미채택 문구로 재승인하지 않는다. [신규 RECEIVED Domain](docs/architecture/29-import-session-creation-model.md)과 [검증 범위](engineering/IMPORT_SESSION_DOMAIN_VERIFICATION.md)는 명시된 첫 구현이다. [Application/Store·조립](docs/architecture/30-import-creation-admission.md)과 [실제 PostgreSQL 검증](engineering/IMPORT_CREATION_VERIFICATION.md)은 명시된 in-process Create 범위다. 초기 pin 공급은 [ADR-0003](docs/adr/0003-manifest-backed-import-pins.md)·[provider/legacy 설계](docs/design/import-pin-provider.md)의 불변 manifest 방향을 따른다. 구조·identity·지원 승인과 decoder 미지원/손상을 구분한다. 파일 schema/예산/선택은 [manifest 계약](docs/design/import-pin-manifest.md), 실제 Compute bridge/hash 검증 범위는 [대응 검토](docs/design/import-pin-compute-mapping.md)를 따른다. [ADR-085 적용](docs/design/import-pin-policy-adoption.md)의 신규 hash·Normalizer/Reconstruction 범위·terms 사전 고정·같은 Tx의 원 승인 출처/실패 규칙은 확정됐다. [신규 고정 vector/검토](engineering/IMPORT_PIN_VECTOR_REVIEW.md)·[Go identity 격리 검증](engineering/IMPORT_PIN_IDENTITY_VERIFICATION.md)과 [출처/terms 논리 계약](docs/design/import-pin-provenance-storage.md)·[확정 소비자 값/실패·replay 계약](docs/design/import-pin-consumer-contract.md)·[값/Native binding 격리 구현](docs/architecture/31-import-pin-values.md)·[Native Create/Store 연결](docs/architecture/32-import-native-admission.md)·[격리 검증/잔여 조건](engineering/IMPORT_NATIVE_ADMISSION_VERIFICATION.md)·[물리 저장/Tx 우선안](docs/design/import-pin-physical-storage.md)·[Origin SQL 격리 검증/잔여 IPS](engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)·[실제 UNKNOWN/원 fence 복구 범위](engineering/IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)·[artifact 공급 경계](docs/design/import-pin-artifact-supply.md)·[payload Schema/예산](docs/design/import-pin-supply-contract.md)·[release 신뢰 계약](docs/design/import-pin-release-verification.md)·[정적 검증](engineering/IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md)·[실제 source 지원 후보/격리 순서](docs/design/import-pin-support-candidate.md)·[legacy inventory](docs/design/import-pin-legacy-inventory.md)를 따르며 구조 예시를 승인 profile/vector로 사용하지 않는다. [전체 공급 검증/provider 격리 구현](docs/architecture/33-import-pin-provider.md)과 [실제 검증/잔여 범위](engineering/IMPORT_PIN_PROVIDER_VERIFICATION.md)는 명시적 root 준비·불변 snapshot·in-process Create 연결까지다. [ADR-0005 설치/승인 정책](docs/adr/0005-protected-import-pin-installation.md)과 [파일/approval record·수용 범위](docs/design/import-pin-installation-policy.md)는 확정됐다. [local installer 격리 구현](docs/architecture/34-import-pin-installer.md)·[IPI별 검증/잔여 범위](engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md)는 local 파일/승인 record decoder·exact verifier와 in-process Create까지다. [ADR-0007 startup/활성화 정책](docs/adr/0007-capability-startup-and-activation.md)·[runtime 연결/IRT](docs/design/import-pin-runtime-integration.md)은 단일 설정·startup 예산/소유 cleanup·readiness/요청 권위 분리와 실제 build/권위/DB/ID 조건을 확정한다. [정책 검토](engineering/RUNTIME_ACTIVATION_POLICY_REVIEW.md)와 [health-only Main 수명 구현/검증](engineering/STARTUP_LIFECYCLE_VERIFICATION.md)을 구분한다. Main은 ReadSettings의 고정 입력과 하나의 startup parent로 pool/health handler·listener를 준비하며 업무 활성화는 별도다. [Windows 기준 비교/진단](engineering/WINDOWS_LISTENER_DIAGNOSTIC.md)에서 변경 전 10014 재현·현재 Main listener/10014 관측을 구분한다. startup 실패는 고정 stage와 선택적 숫자 OS 코드만 로그에 남기며 raw 오류/경로/DB URL을 출력하지 않는다. [36번 명시 준비](docs/architecture/36-import-bootstrap-preparation.md)·[검증](engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)에 따라 pin 전용 config/.env와 bounded startup parent의 PrepareImportCreator를 격리 구현했다. pool/Runner는 빌려 쓰며 pin의 Main 연결/업무 HTTP/Worker job 활성화·실제 운영 승인/측정은 포함하지 않는다. ADR-0006의 정상 Next 자동 INSERT 제거·명시 fixture·소비자 오류/replay는 [격리 검증](engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)했다. 실제 node registry/seed·권한/restore는 활성화 전 조건이다. 실제 승인 release/build/report·보호된 운영 설치·legacy decoder/DB 수용·authority·전체 상태 Restore·Validate/Retry·HTTP/운영은 별도다.

## 강제할 경계
- Module First: tradingrecord, analysis, 상위 workflow. 불필요한 빈 패키지 생성 금지.
- analysis는 tradingrecord 공개 contract만 사용한다. tradingrecord는 analysis를 import하지 않는다.
- bootstrap은 모듈 root의 공개 조립 API만 사용한다. 업무 코드가 모듈 root handle을 받지 않는다. 중첩 internal을 직접 import하지 않는다.
- 공개 범위는 exported/unexported·중첩 internal로, 금지된 계층 import는 Architecture Test/CI로 통제한다. module.go는 조립 관례이며 접근 제어 장치가 아니다.
- domain은 HTTP/SQL/SDK/adapter/application을 모른다. application은 구체 adapter를 모른다.
- 모듈 간 계약에 Aggregate, pgx.Tx, persistence row, HTTP DTO를 노출하지 않는다.
- 의존 import 세부 기준은 `docs/architecture/10-dependency-rules.md`, 조립은 [ADR-0004](docs/adr/0004-explicit-module-composition.md)·[09번](docs/architecture/09-composition.md)을 따른다. root는 공개 API, 자기 internal/composition은 기능별 상세 연결이며 Create/List마다 wiring을 만들지 않는다. 현재 tradingrecord에 적용했으며 [이전/회귀 기록](engineering/COMPOSITION_REFACTOR_VERIFICATION.md)을 따른다.
- platform은 기술만 소유한다. Scope Guard·소유권·발행 정책은 업무 모듈 소유다.
- 공통 BaseAggregate/BaseRepository, 사용하지 않는 port/adapter를 선제 도입하지 않는다.
- 신규 Go Aggregate ID는 Snowflake다. Domain은 typed ID만 소유하며 Application에 생성 능력을 주입한다.
  기존 UUID/ID·Compute/token/hash 계약은 보존한다. [ADR-0006](docs/adr/0006-explicit-snowflake-state-provisioning.md)·[35번 발급 계약](docs/architecture/35-snowflake-allocation-lifecycle.md)은 정상 Next의 missing row 자동 생성 금지/ErrState·초기화/seed 분리 정책이다. 정상 Next의 기존 row 전용 발급과 missing ErrState는 구현·격리 검증했으며 reset/restore·운영 상한/권한 검증을 대신하지 않는다. legacy 저장/참조 인계와 node ID·재기동 안전성은
  [21번](docs/architecture/21-coding-conventions.md#aggregate-id-snowflake)에 따라 검증한다.

## 정합성
- Record/Analysis 원자적 변경은 동일 실제 PostgreSQL Tx에 참여한다.
- Tx-bound capability와 조립 전용 명시 scope는 [ADR-0001](docs/adr/0001-transaction-bound-capabilities.md)의 구현 방향이다.
- Context Tx lookup을 업무 의존성 전달로 쓰지 않는다. Runner는 internal/platform/database에 구현했으며 실제 업무 binding/멱등 복구/환경 gate는 남아 있다.
- 외부 Compute/Storage 호출은 DB Tx 밖에서 수행한다. callback 내 비동기 DB 작업 금지.
- 사용자 소유권과 현재 Scope Guard를 모두 검증한다. Worker도 발행 전 재검증한다.
- 입력·결과·version/hash는 정본 vector로 검증한다. float64로 금액·큰 ID를 손실시키지 않는다.
- ACK는 결과 disposition과 outbox의 Commit 이후 전송한다.
- Raw-only 삭제와 Book 삭제를 혼동하지 않는다. 재처리 R2/A2는 함께 공개한다.

## 작업 완료
문서 작업은 링크·정본 충돌·diff를 검사한다. 코드 생성 이후 format/vet/unit/import-boundary 및
변경에 필요한 PostgreSQL 테스트를 실행한다. E2E 전 integration 계약 동기화 검사가 필수다.
문서 링크·anchor는 `python -B scripts/check-doc-links.py --changed`(전체는 인수 없이)로 검사한다.
실행 절차는 [verify-change skill](.agents/skills/verify-change/SKILL.md)을 따른다.
아직 존재하지 않는 명령·테스트·서버를 실행했다고 보고하지 않는다. 실패·미실행을 구분한다.
테스트 DB는 integration 전용이다. 기존 사용자 데이터 DB를 테스트 초기화 대상으로 사용하지 않는다.

## Go 코드 검토

인터페이스는 실제 소비자 기준으로 작게 만들고 모든 Use Case에 강제하지 않는다. 함수 주입도
허용하되 adapter→application 구현 의존은 피한다. zero value/복사/typed nil/오류 wrapping,
goroutine join/stream Close/context 수명 규칙은 Go 설계 문서를 따른다.
mutable Aggregate는 도메인 상태를 자체 private field로 직접 선언하는 것을 기본으로 한다. Snapshot은 필요한 복원/저장 경계 값으로 쓰며 모든 Aggregate에 강제하지 않는다.
Aggregate 파일은 package/import 다음에 핵심 Aggregate struct를 먼저 두고 보조 타입·공개 생성/행동·private helper 순으로 읽히게 작성한다. 이름·흐름·선언 순서도 가독성 리뷰 대상이다.
[21번 Tx 읽기 단위](docs/architecture/21-coding-conventions.md#application의-tx-이름과-읽기-단위)에 따라 Application이 경계를 소유하고 실제 Tx 함수는 withTx로 표현한다. 긴 callback만 private 업무 함수로 분리하며 [현재 적용/회귀](engineering/APPLICATION_TX_FLOW_VERIFICATION.md)를 따른다.
[21번 줄바꿈 규칙](docs/architecture/21-coding-conventions.md#줄바꿈과-의미-단위)에 따라 호출/오류/정리는 묶고 의미가 바뀌는 지점은 빈 줄로 구분한다.
짧은 호출까지 기계적으로 펼치거나 줄 수/길이만으로 helper를 추가하지 않는다.
New/Restore/private validate·업무 전이·저장 검증을 구분하고 getter는 값/복사만
노출한다. 공통 부모/interface로 형식을 강제하지 않는다. event queue는 필요 시 private 합성하며
확정 commit/Outbox와 메모리 clear를 구분한다. Port는 기능/능력, Adapter는 구현 대상별로 나눈다.
저장 Port는 [23번](docs/architecture/23-reader-store-contracts.md)의 조회용 Reader/변경용 Store를
따른다. command의 Aggregate 로드도 Store 책임이다. 신규 Insert·조건부 Update·expected version을
구분하고 LoadByID/GetByID/List·부재 의미를 명시한다. 실제 소비자 없는 SaveAll/CRUD는 생성하지 않는다.
같은 Domain 오류라도 New 입력/Restore 저장 이상을 구분한다. Update 0건을 무조건 version conflict로
단정하지 않고 no-op도 현재 Guard 검증 후 판단한다. 원본/hash 시각을 일괄 정규화하지 않는다.
NULL/미지정/0·false를 구분하고 새 공개 오류·client version·부분 수정 schema는 context에서 먼저 확정한다.

## Git 작업

브랜치/커밋/PR은 [GIT_WORKFLOW.md](docs/GIT_WORKFLOW.md)를 따른다. 저장소명이 아닌 기능
scope를 사용하고 의미 단위로 커밋한다. main 직접 push와 에이전트의 PR merge는 수행하지 않는다.

## PR 본문 형식

`.github/pull_request_template.md`를 기준으로 `Summary`, `Changes`만 항상 포함한다.
제목은 영어 H2(`## Summary`), 본문은 한국어로 작성하고 전문 용어·식별자·명령은 원문을 사용한다.
Summary는 해결하는 문제와 변경 결과, Changes는 리뷰에 필요한 핵심 변경을 간결하게 설명한다.
같은 내용을 여러 항목에 반복하거나 매번 동일한 영향 없음·링크·검증 문구를 넣지 않는다.

Validation, Impact, Related Links, Migration Plan, Rollback, Evidence, Review Notes 등은
이번 변경의 검토·적용 판단에 필요한 내용이 있을 때만 영어 H2로 추가한다. 해당 사항이 없으면
항목 자체를 생략하며 `해당 없음`으로 채우지 않는다. 관련 링크는 필요한 설명에 직접 연결해도 된다.
검증을 기재하면 실제 실행 결과와 실패·미실행·제약을 구분한다. 중요한 실패나 검증 공백,
호환성 변경·선행 PR·반영/복구 순서는 형식을 줄인다는 이유로 생략하지 않는다.
E2E/성능 주장에는 실제 증적을 연결한다. 제목은 커밋 컨벤션을 따르고 대화 이력 대신 최종 변경을 설명한다.
API/CLI로 생성·갱신하는 PR도 같은 기준을 적용한다. 이 작성 규칙이 CI에서 자동 강제된다는 뜻은 아니다.

## 현재 실행 기반

cmd는 signal/exit/bootstrap만 담당한다. bootstrap은 pool 소유·종료를 위한 SDK handle만 보관하며
SQL/업무 판단을 넣지 않는다. runtime이 experiments/testsupport를 import하지 않도록 검사한다.
테스트 지원은 internal/testsupport/postgres이며 loopback refinvest_integration만 허용한다.
Worker 기본은 standby/ready 503이다. 명시 [raw-upload-recovery 모드](docs/architecture/16-runtime-foundation.md#raw-upload-recovery-worker)는 준비된 원장/스토리지에서 복구 배치를 실행한다. API readiness는 DB 기술 Tx 검사다.
종료는 요청 admission 중단→제한 drain→handler join→pool Close 순서다. ErrUndrained는 fatal process
exit 경계이며 pool을 먼저 닫지 않는다. 상세 설정·실행/검증 명령은 16번 문서를 따른다.

Main은 `config.ReadSettings`로 process env→실행 디렉터리 `.env`의 지원 입력을 한 번 고정하고 Settings.Runtime으로 typed 설정을 만든다.
같은 Settings.ImportPins는 명시 소비자만 호출한다. 호환용 LoadWithDotEnv/LoadImportPinsWithDotEnv는 호출마다 독립 snapshot이며 함께 쓰려면 Settings를 공유한다.
파일 부재만 허용하고 문법/읽기 오류는 시작 전에 거절한다. process 환경을 수정하거나 업무 계층에서 dotenv를 읽지 않는다.
지원 구문/64 KiB·값을 숨긴 오류는 16번 문서·기존 dotenv 검증과 최신 startup 검증을 따른다.

## 첫 업무 조회 경계

tradingrecord.Module.Bind는 Account/Book 조회 capability만 조립한다. bootstrap.NewOwnerQueries는
실제 Runner와 연결하지만 HTTP에 mount하지 않는다. OwnerID는 인증 증명이 아니며 future inbound는
서명된 위임의 검증 결과만 전달한다. 단일 statement snapshot·READ COMMITTED·owner/parent/tombstone
검사를 유지한다. 쓰기 권한이나 grant 발급으로 재사용하지 않는다. archive·DB history/baseline을
확정하기 전에 공개 API/command/migration 인계 완료로 표시하지 않는다.

## 계약 초안과 DB 이력 조사

context ADR-074는 원 초안이며 두 GET의 보안은 ADR-086이 좁게 채택했다. 18번 설계와 engineering/OWNER_QUERY_HANDOVER_REVIEW.md를
읽되 정책 채택과 실제 보안/HTTP 활성화를 구분한다. 후속 [ADR-083 채택 정책](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)은 Book metadata Get/List만 확정했으며 [Go 연결/미구현 범위](engineering/BOOK_METADATA_POLICY_REVIEW.md)를 따른다. 생성/replay·삭제/grant와 ADR-074/075 전체를 확대 채택하지 않는다. filename-only integration 장부와
Flyway checksum/history를 구분한다. 미기록 migration 재실행·자동 baseline/repair는 하지 않는다.

## Authority 실험 경계

context의 Member authority/키 운영 초안과 Go 19번 설계를 읽는다. experiments/memberauthority는
synthetic token과 실제 TLS transport만 시험한다. production에서 import하지 않으며 Expected struct의
export 여부를 검증된 principal의 증거로 쓰지 않는다. Core role/existence/logout을 Member 접근 차단이나
즉시 위임 철회로 재해석하지 않는다. 실제 issuer/권위 상태/운영 검증 뒤에만 포팅한다.

## 위임 서명 실험 경계

[20번 설계](docs/architecture/20-delegation-ingress.md)를 따른다. experiments/memberauthority/internal/ingress는
실제 RSA 검증을 수행하지만 좁은 초안 profile 실험이다. production JWT library/보안 리뷰를 대체하지 않는다.
service credential→서명/profile/actor→authority의 단일 경로를 유지하고 caller가 만든 Expected를 principal로
받지 않는다. Core issuer/권위 DB·Member policy·production 인증 구현 완료로 해석하지 않는다.

## Account/Book 쓰기 기반

[27번](docs/architecture/27-account-book-models.md)과 [ADR-0002](docs/adr/0002-durable-snowflake-allocation.md)를 읽는다.
Domain은 명시 ID/시각과 순수 검증만 사용하고 IANA 이름 catalog는 SDK에서 고정한다. 현재 Scope projection을
쓰기 Guard로 재사용하지 않는다. Snowflake는 node별 DB 상태를 commit 후 반환하며 business Runner 안에서
호출하지 않는다. node registry/legacy seed/schema migration은 보류하며 runtime 자동 등록·기존 UUID 변환은 하지 않는다.


## 재처리 채택 정책과 후속 설계

Context ADR-080/081과 ADR-082 신규 profile 정책은 해당 범위가 채택/확정됐다. 정확 wire/consumer·실제 수용과 다른 후보는 개별 상태를 확인한다.
[준비도](engineering/DESIGN_READINESS.md)·[재처리 자료 지도](docs/design/README.md)에서 최신 연결을 읽고 과거 미채택 문구로 재승인을 요구하지 않는다.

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

## 에이전트 도구 호환

이 파일은 Codex와 Claude Code가 공유하는 단일 정본이다. Claude는 [CLAUDE.md](CLAUDE.md)의 `@AGENTS.md` import로 읽는다.
도구 전용 설정만 `CLAUDE.md`·`.claude/`에 두고 규칙을 복제하지 않는다. 공용 절차는 `.agents/skills/`가 정본이다.
Codex 기본 `project_doc_max_bytes`(32 KiB)를 넘으면 지시가 잘리므로 진행 상황은 구현 현황·준비도에 기록한다.
