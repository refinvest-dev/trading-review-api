# Trading Review Go — agent instructions

이 저장소는 독립 Trading Review Go API/Worker를 소유한다. 제품 정본은 `../../context`,
실행 조합·E2E는 `../../integration`이다. sibling checkout을 runtime dependency나 submodule로 넣지 않는다.
이 파일은 Codex와 Claude Code가 공유하는 작업 규칙 정본이다. 기능별 진행·채택·검증 상태는 이 파일에 두지 않고
아래 상태 진입점에서 찾는다.

## 상태 진입점

- 실제 코드·증적·남은 gate: [IMPLEMENTATION_STATUS](engineering/IMPLEMENTATION_STATUS.md)
- 작성·결정·미결 조건: [설계 준비도](engineering/DESIGN_READINESS.md)
- 업무별 설계·검증 기록: [업무별 읽기 지도](docs/design/README.md)
- 기능별 격리 구현 경계(Account/Book 생성·조회·목록, Import 생성·조회·업로드·pin, 삭제 Worker 등)는
  위 문서가 연결하는 해당 `engineering/*_VERIFICATION.md`를 따른다.
- 초기 [설계 재검토](engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)와 개별 리뷰의 과거 상태/SHA는 당시 조사 범위로 읽는다.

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
상태 진입점에서 필요한 모듈만 선택하고 실제 코드 상태는 IMPLEMENTATION_STATUS와 source로 확인한다.
제품 정본/채택 상태는 Context가 우선하며 Go가 미채택 wire/enum/hash·정책을 독자 활성화하지 않는다.
Context가 채택한 ADR은 과거 DRAFT·미채택 문구를 근거로 재승인을 요구하지 않는다. 반대로 좁게 채택된 범위
(예: ADR-086의 두 metadata GET)를 ADR-074/075 전체·다른 operation·쓰기/Worker 권한으로 확대하지 않는다.
operation마다 전용 위임 scope/profile을 쓰며 다른 operation(예: 단건 read)의 scope/flag를 상속하지 않는다.
설계 검토와 명시 범위의 격리 구현을 구분한다. 정책 채택·설계 작성·격리 구현·Main 선택·실제 서비스 수용·운영 인계는
서로 다른 단계이며 앞 단계의 증거로 뒤 단계를 완료 표시하지 않는다.
API Main은 기본 health-only이고 Core 기본 proxy는 비활성이다. 업무 HTTP·Worker 모드는 명시 선택으로만 켜며 운영 인계 gate는 유지한다.
일반 ‘다음 작업’만으로 다른 업무·HTTP 연결·운영 인계로 범위를 확대하지 않는다.
명시한 구현 범위 안의 작은 함수마다 추가 승인을 요구하는 규칙은 아니다.
문서/상태 변화는 지도·준비도·구현 현황의 해당 항목과 실제 증거를 갱신한다. 이 파일에 단계별 진행 문단을 누적하지 않는다.

## Import pin 경계

CreateImportSession과 pin의 채택 정책·격리 구현·잔여 조건은 [Import 생성 범위](docs/design/import-create-implementation.md)와
상태 진입점의 Import 항목을 따른다.
- 구조 예시를 승인 profile/vector로 사용하지 않는다. 구조·identity·지원 승인과 decoder 미지원/손상을 구분한다.
- 공급은 [ADR-0003](docs/adr/0003-manifest-backed-import-pins.md)의 불변 manifest, 설치/승인은
  [ADR-0005](docs/adr/0005-protected-import-pin-installation.md), startup/활성화는 [ADR-0007](docs/adr/0007-capability-startup-and-activation.md)을 따른다.
- pin 준비 capability는 Main의 pool/Runner를 빌려 쓰며 소유·종료하지 않는다.
- 실제 승인 release/build/report·보호된 운영 설치·legacy decoder/DB 수용·authority·전체 상태 Restore·Validate/Retry·
  HTTP/운영 수용과 Snowflake node registry/seed·권한/restore는 활성화 전 별도 조건이다.

## 강제할 경계
- Module First: tradingrecord, analysis, 상위 workflow. 불필요한 빈 패키지 생성 금지.
- analysis는 tradingrecord 공개 contract만 사용한다. tradingrecord는 analysis를 import하지 않는다.
- bootstrap은 모듈 root와 기능 package의 공개 조립 API만 사용한다. 업무 코드가 모듈 root handle을 받지 않는다. 중첩 internal을 직접 import하지 않는다.
- 공개 범위는 exported/unexported·중첩 internal로, 금지된 계층 import는 Architecture Test/CI로 통제한다. module.go는 조립 관례이며 접근 제어 장치가 아니다.
- domain은 HTTP/SQL/SDK/adapter/application을 모른다. application은 구체 adapter를 모른다.
- 모듈 간 계약에 Aggregate, pgx.Tx, persistence row, HTTP DTO를 노출하지 않는다.
- 의존 import 세부 기준은 `docs/architecture/10-dependency-rules.md`, 조립은 [ADR-0004](docs/adr/0004-explicit-module-composition.md)·[09번](docs/architecture/09-composition.md)을 따른다. 모듈 안의 기능 package(`<module>/<feature>/`와 자기 internal)는 [ADR-0008](docs/adr/0008-feature-packages-within-a-module.md)의 적용 범위(tradingrecord의 `deletion`, `normalization`, `importing`, `ownerread`, `account`, `book`, `analysisadmission`, `analysisaccess`, `analysisreview`, `ledgerread`와 analysis의 `deletion`, `input`, `admission`, `runquery`, `resultquery`, `ownerhttp`, `preparation`, `submission`, `tracking`, `publication`)에만 적용한다. 그 밖에는 root는 공개 API, 자기 internal/composition은 기능별 상세 연결이며 Create/List마다 wiring을 만들지 않는다. 현재 tradingrecord에 적용했으며 [이전/회귀 기록](engineering/COMPOSITION_REFACTOR_VERIFICATION.md)을 따른다.
- platform은 기술만 소유한다. Scope Guard·소유권·발행 정책은 업무 모듈 소유다.
- 공통 BaseAggregate/BaseRepository, 사용하지 않는 port/adapter를 선제 도입하지 않는다.
- 신규 Go Aggregate ID는 Snowflake다. Domain은 typed ID만 소유하며 Application에 생성 능력을 주입한다.
  기존 UUID/ID·Compute/token/hash 계약은 보존한다. [ADR-0006](docs/adr/0006-explicit-snowflake-state-provisioning.md)·[35번 발급 계약](docs/architecture/35-snowflake-allocation-lifecycle.md)에 따라
  정상 Next는 기존 row에서만 발급하고 missing row는 자동 생성하지 않고 ErrState다. 초기화/seed는 분리하며
  격리 검증이 reset/restore·운영 상한/권한 검증을 대신하지 않는다. legacy 저장/참조 인계와 node ID·재기동 안전성은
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
Worker 기본은 standby/ready 503이다. 명시 Worker 모드(예: [raw-upload-recovery](docs/architecture/16-runtime-foundation.md#raw-upload-recovery-worker))만 준비된 원장/스토리지에서 업무 배치를 실행한다. API readiness는 DB 기술 Tx 검사다.
종료는 요청 admission 중단→제한 drain→handler join→pool Close 순서다. ErrUndrained는 fatal process
exit 경계이며 pool을 먼저 닫지 않는다. 상세 설정·실행/검증 명령은 16번 문서를 따른다.

Main은 `config.ReadSettings`로 process env→실행 디렉터리 `.env`의 지원 입력을 한 번 고정하고 Settings.Runtime으로 typed 설정을 만든다.
같은 Settings.ImportPins는 명시 소비자만 호출한다. 호환용 LoadWithDotEnv/LoadImportPinsWithDotEnv는 호출마다 독립 snapshot이며 함께 쓰려면 Settings를 공유한다.
파일 부재만 허용하고 문법/읽기 오류는 시작 전에 거절한다. process 환경을 수정하거나 업무 계층에서 dotenv를 읽지 않는다.
지원 구문/64 KiB·값을 숨긴 오류는 16번 문서·기존 dotenv 검증과 최신 startup 검증을 따른다.
Main은 이 고정 입력과 하나의 유한 startup parent로 pool/handler·listener를 준비하고 실패 시 소유 자원을 정리한다(ADR-0007).
startup 실패는 고정 stage와 선택적 숫자 OS 코드만 로그에 남기며 raw 오류/경로/DB URL을 출력하지 않는다.

## 첫 업무 조회 경계

`tradingrecord/ownerread`의 Bind는 Account/Book 조회 capability만 조립한다. bootstrap.NewOwnerQueries는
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

## 재처리·receipt 설계

Context ADR-080/081과 ADR-082 신규 profile 정책은 해당 범위가 채택/확정됐다. 자료는
[재처리·receipt 지도](docs/design/README.md#재처리-정책receipt-상세)에서 고르고 정확 wire/consumer·다른 후보는 개별 상태를 확인한다.
정책 확정과 실제 cleanup/부재/복원·consumer/HTTP·메모리·업무 수용·물리/운영 DDL은 별개다.
receipt 필드/witness/key/codec 자료는 새 보안/업무 구현 완료를 뜻하지 않는다. 격리 SQL 실험은 선택한 synthetic 성질만 검증하며
요청의 문자/byte/개수/depth 측정은 실제 HTTP/메모리·업무 수용이 아니다.

## 에이전트 도구 호환

Claude Code는 [CLAUDE.md](CLAUDE.md)의 `@AGENTS.md` import로 이 파일을 읽는다.
도구 전용 설정만 `CLAUDE.md`·`.claude/`에 두고 규칙을 복제하지 않는다. 공용 절차는 `.agents/skills/`가 정본이다.
Codex 기본 `project_doc_max_bytes`(32 KiB)를 넘으면 지시가 잘리므로 진행 상황은 상태 진입점 문서에 기록한다.
