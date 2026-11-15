# Trading Review Go — agent instructions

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
현재 context는 sibling checkout으로 읽는다. 아직 snapshot 동기화나 CONTEXT_REVISION을 구축한
상태가 아니므로 핀·검사 성공을 주장하지 않는다. ADR-071은 초안이며 구현 요구사항이 아니다.

## 현재 작업 단계: 구현 전 설계 검토

새 업무 코드를 이어 구현하기 전에 Domain 경계/불변식·Use Case·Command/Query/Result·API req/res·
저장/Tx/Guard·오류/멱등성·Acceptance 기준을 정리하고 리뷰해 범위를 확정한다.
[설계 재검토](engineering/PRE_IMPLEMENTATION_DESIGN_REVIEW.md)와
[입출력 경계안](docs/architecture/28-usecase-api-boundaries.md)을 먼저 읽는다.
Account/Book 상세 검토는 [Domain 카드](docs/design/account-book-domain.md)와
[8개 Use Case 카드](docs/design/account-book-usecases/README.md)·[API 매핑](docs/design/account-book-api-mapping.md)을 이어 읽는다.
공개/내부 wire의 제안은 API 매핑이 연결하는 context DRAFT를 먼저 읽고, Go에서 독자적으로 채택하지 않는다.
ImportSession/Artifact/NormalizationRun은 [Domain 카드](docs/design/importing-domain/README.md)에서
Session 소속·독립 Run 상태·입력 pin/수명·source 수정 후보를 읽는다. 이어서
[Import 9개 Use Case·API 매핑](docs/design/importing-usecases/README.md)에서 C/Q/Result·stream·접수/조회·삭제
경계와 정본 차이·미실행 계획을 읽는다. [계약 후보 연결](docs/design/importing-contract-review.md)에서
Context ADR-076·IC-P01~P06의 미채택 권장안·consumer 영향·적용 gate를 확인한다.
[내부 Import HTTP 초안 연결](docs/design/importing-http-contract-draft.md)에서 9개 operation·별도 profile·
static 사례와 authority/write 선행 gate·snapshot 의존을 읽는다. 이어서 [Import 저장/Tx 검토](docs/design/importing-storage/README.md)의
소비자 Port·일반 Update/Admission/Publication·전체 lock graph·Object/Stage/ACK·legacy 인계와 24개 미실행 계획을 읽는다.
[최신 전파 기록](engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md)은 이전 main과 최신 candidate의 SHA/증거를 구분한다.
[Normalization Worker 실행 명세](docs/design/normalization-worker/README.md)에서 10개 실행 단계·독립 counter/시계·
UNKNOWN/grant key 보존·bounded result/ACK·삭제/종료 규칙과 28개 미실행 계획을 읽는다.
[Import 저장 Port/SQL 계약안](docs/design/importing-persistence/README.md)에서 P01~P14 소비자 능력·typed receipt/오류·
CAS/counter·request fence/parent lock·sealed stage/삭제 proof와 새 16개 미실행 계획을 읽는다.
[Import 통합 판정표](docs/design/importing-decisions.md)와 [리뷰 기록](engineering/IMPORT_INTEGRATED_DESIGN_REVIEW.md)에서
IT-T01~T08·IC 후보/환경 조건·계층별 불일치 수정·기존 계획 연결을 확인한다. namespace fence와 Guard 뒤 semantic claim은 다르다.
[Ledger Domain/모듈 계약](docs/design/ledger-domain/README.md)에서 불변 Revision·Manifest·record membership/근거·
ReviewUnit/Allocation·V2 supplement와 Analysis/Workflow 경계·10개 source 리뷰·16개 미실행 계획을 읽는다.
신규 Snowflake와 legacy UUID 저장·createdAt/lineage·public Query/evidence shape 차이를 누락값 보정으로 해결하지 않는다.
[Ledger 8개 Use Case/능력 카드](docs/design/ledger-usecases/README.md)에서 public Query 2개·모듈 조회 4개·내부 발행 2개의
C/Q/Result·현재 Guard/read snapshot·Tx owner/참여자·API 매핑·LP01~05 미채택 후보와 새 20개 미실행 계획을 읽는다.
[Ledger Context 계약 연결](docs/design/ledger-contract-review.md)에서 ADR-077·같은 LP01~05의 의미/대안·consumer·LR-G01~08과
14개 미실행 계획·snapshot/복구 순서를 읽는다. 초안 반영은 LP 채택·Ledger ingress/DDL·업무 구현 전환이 아니다.
[Analysis Domain 카드](docs/design/analysis-domain/README.md)에서 bounded Run·Config/source/input pin·불변 결과/Metric/Finding·
7종 internal membership과 public 차이·selection/Record batch·삭제/복합 공개·Go New/Restore/validate를 읽는다.
source 차이 12건을 기록했고 새 18개 수용 계획은 미실행이며 Run 취소 projection·logical/source key·public Metric/근거 매핑은 후속 Context 조건이다.
[Analysis Use Case/API 카드](docs/design/analysis-usecases/README.md)에서 public 8개·내부 발행 2개의 C/Q/Result·
req/res·Guard/Tx·read snapshot·입력 준비/once-only binding을 읽는다. source 차이 12건·새 22개 계획은 검토 기록/미실행 계획으로 구분한다.
[Analysis Context 계약 연결](docs/design/analysis-contract-review.md)에서 ADR-078·같은 AP01~06의 의미/대안·consumer/legacy·
AR-G01~08·16개 미실행 계획·snapshot/복구 순서를 읽는다. 후보는 계속 미채택이며 current wire/ingress/DDL·업무 구현 전환이 아니다.
[Analysis HTTP 초안 연결](docs/design/analysis-http-contract-draft.md)에서 public read 9개·내부 10개·별도 service/위임 profile·
req/res·selection·오류/수명·정적 예제/변이와 미실행 수용 gate를 읽는다.
[Analysis 저장/Tx 설계](docs/design/analysis-storage/README.md)에서 Reader/Store·접수/once-only input binding·
공통 lock/CAS/UNKNOWN·stage/일반·복합 공개/ACK·현재 Guard와 조회 snapshot·source 10건/미실행 24개 계획을 읽는다.
[Analysis Worker 명세](docs/design/analysis-worker/README.md)에서 AW01~11·독립 counter/clock·create/grant UNKNOWN·
current status/최초 receipt·bounded result/ACK·Analytics 실제 부재 gate·종료/join과 새 28개 미실행 계획을 읽는다.
[Analysis 저장 Port/SQL](docs/design/analysis-persistence/README.md)에서 APC-P01~15·typed receipt/오류·
request fence/논리 claim·epoch/row version·stage/publication/ACK/control·FK/index 후보와 source 8건/새 16개 미실행 계획을 읽는다.
[Analysis 통합 판정](docs/design/analysis-decisions.md)·[리뷰 기록](engineering/ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)에서
AT-T01~09·계층별 요약 수정·기존 수용 계획 연결·제품 미채택/기술 우선안/증적 대기를 읽는다.
[Workflow 상세 설계](docs/design/workflow/README.md)에서 Record DeletionRequest/ReprocessingRun·Analysis checkpoint의 소유권,
삭제 count/closure/checklist·actual absence/control과 private R2/A2·최종 공개·UNKNOWN/ACK 수명을 읽는다.
[WUC-01~12](docs/design/workflow/usecases.md)의 C/Q/Result·참여 capability/Tx owner와
[source/잔여 조건](docs/design/workflow/review-and-acceptance.md)의 WFR-R01~12·기존 수용 계획·WF-G01~08을 이어 읽는다.
[Context 계약 후보 연결](docs/design/workflow-contract-review.md)에서 ADR-079/WP01~04의 outputs·동기 실패/Run·
replay/retry·accepted Session 보존/child와 WR-G01~08·14개 미실행 assertion을 읽는다.
Workflow 자체 Aggregate/진행 테이블/engine은 없다. 후보는 미채택이며 WF-G01/02도 열려 있다.
[삭제 저장/Tx·checkpoint](docs/design/workflow-deletion-storage/README.md)에서 WUC-01~04·count/closure/workset·
원자 접수/진행·control rank 후보·component proof·Root 이후/remediation과 source 12건·기존 수용 계획 연결을 읽는다.
[리뷰 기록](engineering/WORKFLOW_DELETION_STORAGE_REVIEW.md)은 최신 main CI/전파 상태와 미실행을 구분한다.
[복합 재처리 저장/Tx·실행 단계](docs/design/workflow-reprocessing-storage/README.md)에서 WUC-05/08~12·
원 admission/실패 receipt·child/BindOnce·stable private R2/A2·독립 lease/준비 receipt·최종 공개/UNKNOWN/ACK 수명을 읽는다.
[리뷰 기록](engineering/WORKFLOW_REPROCESSING_STORAGE_REVIEW.md)은 source 12건·기존 수용 연결과 미실행을 구분한다.
[Workflow 소비자 Port/SQL](docs/design/workflow-persistence/README.md)에서 WFP-P01~19·typed receipt/오류·
원 admission/증거/child/최종 공개·조건부 SQL/제약/전체 writer 후보와 source 10건·기존 계획 연결을 읽는다.
[Workflow 통합 판정](docs/design/workflow-decisions.md)·[리뷰 기록](engineering/WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md)의
WT-T01~08·WIR-R01~08·문서 보완/제품 미채택/증적 대기를 확인한다.
[Workflow HTTP/DTO 후보 연결](docs/design/workflow-http-dto-review.md)·
[리뷰 기록](engineering/WORKFLOW_HTTP_DTO_REVIEW.md)에서 기존 삭제 registry/profile 재사용·재처리 4개 후보·
outputs/retry/오류 Run 연결과 C/Q/Result·원 receipt/current trace·authority/중계 경계를 읽는다.
후속 [Workflow OpenAPI 후보 연결](docs/design/workflow-openapi-review.md)·[기록](engineering/WORKFLOW_OPENAPI_REVIEW.md)에서
Context의 public/internal 8개 operation·정적 사례·C/Q/Result/receipt·private projection을 읽는다.
후속 [Workflow consumer 통합 판정](docs/design/workflow-consumer-review.md)·[기록](engineering/WORKFLOW_CONSUMER_REVIEW.md)에서
선언/실제 source·legacy/원 receipt·불명 pin·Web 중계·parent/child projection을 구분한다.
후속 [① identity/hash 논의 연결](docs/design/workflow-identity-policy-review.md)·[기록](engineering/WORKFLOW_IDENTITY_POLICY_REVIEW.md)은
검증 Member owner·신규 문자열/null 후보와 legacy key/profile·중복 방지 경계를 구분한다. ①~④의 최신 권고·적용 조건은 [통합 결정표](docs/design/workflow-policy-decisions.md)를 따른다. 동작 원칙은 채택됐고 미결 상세/실제 수용은 별도다.
정적/문서 성공은 정책 채택/업무 구현 전환이 아니다.
[이전 Import pin의 sync/smoke 증적](engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md)은 해당 SHA 기준이다.
현재 Context ADR-077의 Core snapshot #129는 조사 시 미병합·CI 성공이며 최신 sync/E2E·제품 후보 채택·실제 인계는 별도다.
[저장/Tx·인계 검토안](docs/design/account-book-storage/README.md)을 이어 읽는다. Core metadata 반올림과
기존 truncate 제안의 차이·purge 뒤 read replay/mutating control·V14 remediation 이력을 구분한다.
[잔여 결정 리뷰](docs/design/account-book-decisions.md)에서 기존 확정·우선 권장·증적 대기를 구분한다.
새 권장안은 같은 ID로 갱신하며 초안 PR merge/CI 성공을 정책 채택·구현 전환으로 해석하지 않는다.
[9개 operation 계약 초안 연결](docs/design/account-book-contract-draft.md)에서 Context ADR-075·OpenAPI와
정적 사례/semantic 계획·snapshot/mapping 선행 의존성을 확인한다. vendor extension은 verifier 구현이 아니다.
`docs/design/`의 권장안은 context 정본/채택 정책과 구분하며 코드 구현 승인으로 확대하지 않는다.
현재는 설계 검토 단계다. "다음 작업"만으로 새 Store/Use Case/API 코드 작성으로 자동 전환하지 않는다.
구현 단계로의 명시적 전환과 확정한 범위에 따라 진행하며, 기존 코드/PR merge를 후속 명세 승인으로 확대하지 않는다.
이미 합의한 기능 범위의 모든 작은 함수에 추가 승인 절차를 요구하는 규칙은 아니다.

## 강제할 경계
- Module First: tradingrecord, analysis, 상위 workflow. 불필요한 빈 패키지 생성 금지.
- analysis는 tradingrecord 공개 contract만 사용한다. tradingrecord는 analysis를 import하지 않는다.
- bootstrap은 module.go의 공개 조립 API만 사용한다. 업무 코드가 모듈 root handle을 받지 않는다. 중첩 internal을 직접 import하지 않는다.
- domain은 HTTP/SQL/SDK/adapter/application을 모른다. application은 구체 adapter를 모른다.
- 모듈 간 계약에 Aggregate, pgx.Tx, persistence row, HTTP DTO를 노출하지 않는다.
- 의존 import 세부 기준은 `docs/architecture/10-dependency-rules.md`, 조립은 `docs/architecture/09-composition.md`를 따른다.
- platform은 기술만 소유한다. Scope Guard·소유권·발행 정책은 업무 모듈 소유다.
- 공통 BaseAggregate/BaseRepository, 사용하지 않는 port/adapter를 선제 도입하지 않는다.
- 신규 Go Aggregate ID는 Snowflake다. Domain은 typed ID만 소유하며 Application에 생성 능력을 주입한다.
  기존 UUID/ID·Compute/token/hash 계약은 보존한다. legacy 저장/참조 인계와 node ID·재기동 안전성은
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
아직 존재하지 않는 명령·테스트·서버를 실행했다고 보고하지 않는다. 실패·미실행을 구분한다.
테스트 DB는 integration 전용이다. 기존 사용자 데이터 DB를 테스트 초기화 대상으로 사용하지 않는다.

## Go 코드 검토

인터페이스는 실제 소비자 기준으로 작게 만들고 모든 Use Case에 강제하지 않는다. 함수 주입도
허용하되 adapter→application 구현 의존은 피한다. zero value/복사/typed nil/오류 wrapping,
goroutine join/stream Close/context 수명 규칙은 Go 설계 문서를 따른다.
mutable Aggregate는 New/Restore/private validate·업무 전이·저장 검증을 구분하고 getter는 값/복사만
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
Worker는 job 없는 standby/ready 503이다. API readiness는 DB 기술 Tx 검사이며 제품 준비 완료가 아니다.
종료는 요청 admission 중단→제한 drain→handler join→pool Close 순서다. ErrUndrained는 fatal process
exit 경계이며 pool을 먼저 닫지 않는다. 상세 설정·실행/검증 명령은 16번 문서를 따른다.

설정은 `config.LoadWithDotEnv`가 process env→실행 디렉터리 `.env`→기본값 순서로 로딩한다.
파일 부재만 허용하며 문법/읽기 오류는 시작 전에 거절한다. 전역 환경변수나 업무 계층에서 dotenv를
읽지 않는다. 지원 구문/64 KiB·값을 숨긴 오류는 16번 문서와 `engineering/DOTENV_LOADING_VERIFICATION.md`를 따른다.

## 첫 업무 조회 경계

tradingrecord.Module.Bind는 Account/Book 조회 capability만 조립한다. bootstrap.NewOwnerQueries는
실제 Runner와 연결하지만 HTTP에 mount하지 않는다. OwnerID는 인증 증명이 아니며 future inbound는
서명된 위임의 검증 결과만 전달한다. 단일 statement snapshot·READ COMMITTED·owner/parent/tombstone
검사를 유지한다. 쓰기 권한이나 grant 발급으로 재사용하지 않는다. archive·DB history/baseline을
확정하기 전에 공개 API/command/migration 인계 완료로 표시하지 않는다.

## 계약 초안과 DB 이력 조사

context ADR-074는 미채택 초안이다. 18번 설계와 engineering/OWNER_QUERY_HANDOVER_REVIEW.md를
읽되 토큰 숫자/이름·archive 허용을 runtime에 적용하지 않는다. filename-only integration 장부와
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

[ADR-080 채택 정책](docs/design/workflow-policy-decisions.md)·[기록](engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)을 최신 정본 연결로 읽는다.
①~④ 동작 원칙은2026-11-15 명시 채택됐다. exact schema/code·request/receipt 비교·수명/삭제/key 재사용·profile/legacy는 관련 구현 전 문서로 확정한다.
업무/Tx/오류·잠금 의미는 선행 설계하고 물리 table/Port·struct/함수/파일은 상세 설계·구현 검증으로 구체화한다.
채택 범위에 재승인을 요구하지 않는다. 과거 미채택 기록보다 현재 범위가 우선하며 다른 DRAFT·미결 상세·업무 구현/운영 활성화는 별도다.


ADR-080 후속 [request/receipt·No-Run 계약](docs/design/workflow-admission-contract.md)·[기록](engineering/WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)을 읽는다.
No-Run422는 REPROCESSING_SOURCE_PIN_UNAVAILABLE/UnpinnedSourceRejectionV2Draft의4필드만 허용하며 기존 실패 code의 Run 참조는 유지한다.
**ADR-081 수명은 명시 확정됐다**: 최소 원장 Book 수명·추가 진단 최초decision+30일·삭제 후 최소 차단 control 완료/복구+180일. [기록](engineering/WORKFLOW_RECEIPT_RETENTION_REVIEW.md)을 읽고 과거 대기를 이유로 재승인받지 않는다.
관련 명시 삭제/현재 Guard·원장 purge/차단 사이 예약 공백 금지·owner+operation key 차단을 유지한다. 최소 자료/보안·clock/전환/cleanup·경합/복원·업무 구현/활성화는 별도다.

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
