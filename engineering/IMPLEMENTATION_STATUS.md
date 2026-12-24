# Trading Review Go 현재 구현 상태

> **Owner Query 보안 채택:** Context ADR-086은 두 metadata 단건 GET의 서비스 인증·RS256 위임·현재 authority·오류/키 운영 정책을 확정했다.
> [Go 적용 지도](../docs/design/owner-query-auth-policy.md)를 먼저 읽는다. Core issuer/state·Go 인증 capability와 [두 GET HTTP Handler](OWNER_QUERY_HTTP_VERIFICATION.md)는 명시 준비/격리 검증했다. ADR-074 전체·목록/쓰기/Worker 권한, 실제 키/회원 초기화·HTTP/운영 수용은 별도다.

기준일: 2026-12-25. 2026-12-25에는 Account/Book·ImportSession의 서비스 수용 문장을 integration `9c17086`의 검증 문서와, Analysis의 결과 조회·운영 규칙 문장을 Context `3106d56`과 대조해 갱신했다. 코드와 테스트를 다시 실행한 것은 아니다. 2026-12-20에는 ImportSession 삭제, API endpoint, Worker 행만 source와 대조해 갱신했다. 2026-12-14~18의 병합(Go #212~#238, Context #111·#112, Core #200·#201·#203·#204, integration #91·#92)은 삭제 Worker·Core 중계·서비스 E2E, Raw-only 삭제의 Core Auth·중계·서비스 E2E와 상위 삭제의 연결, Import 검증 접수 행에 반영했다. 다른 항목은 각 행의 검증 기록 시점을 따르며 이 날짜에 다시 확인했다는 뜻이 아니다. **이 문서는 실제 코드와 증적의 진입점**이다. CreateAccount·CreateBook 저장과 Account/Book metadata 단건·목록, CreateImportSession 접수/원 replay를 구현·검증했다. [Book 목록 Go admission/HTTP](BOOK_LIST_HTTP_VERIFICATION.md)와 [Main의 독립 선택·수명](BOOK_LIST_RUNTIME_VERIFICATION.md)을 연결했다. Core 중계와 함께 [Book 목록 실제 수용](BOOK_LIST_SERVICE_ACCEPTANCE.md)에서 경합·취소·종료 10개와 scope·페이지·소비자 7개를 연결했다. 운영 인계는 별도다. Account 목록의 HTTP는 [명시 Main 선택/수명](ACCOUNT_LIST_RUNTIME_VERIFICATION.md)까지 연결했으며 [일반 Main16개·snapshot8개 실제 수용](ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)을 각각 연결했다. 실제 Web UI·전체 AL-A·성능/운영은 별도다.
[CreateBook ADR-090 저장 검증](BOOK_CREATION_AUTHORITY_RECOVERY_VERIFICATION.md)에서 현재 Member의 Tx 잠금, 레거시 timezone 재호출과 실제 커밋 응답 유실을 검증했다. [Book 생성 전용 위임과 내부 POST](BOOK_CREATION_HTTP_VERIFICATION.md)를 모듈에서 격리 조립했다. [Go Main 선택과 수명](BOOK_CREATION_RUNTIME_VERIFICATION.md)과 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/9c170864c87fa8fb9bdf562f962c718436314949/docs/book-create-service-e2e.md)(2026-12-01, 격리 9개 시나리오)를 연결했다. 운영 이관은 별도다.
[CreateAccount 회원 권한](ACCOUNT_CREATION_AUTHORITY_VERIFICATION.md)은 ADR-089의 동일 트랜잭션 검사와 Core 차단 경합을 격리 검증했다. [실제 커밋 응답 유실과 같은 키 복구](ACCOUNT_CREATION_UNKNOWN_RECOVERY_VERIFICATION.md)까지 격리 검증했다. [생성 전용 Go POST](ACCOUNT_CREATION_HTTP_VERIFICATION.md)는 TLS·권위 fixture·실제 PostgreSQL과 연결했다. [Core capability](https://github.com/refinvest-dev/core-api/pull/168)와 [Go Main 선택](ACCOUNT_CREATION_RUNTIME_VERIFICATION.md)이 연결됐다. [서비스 E2E](https://github.com/refinvest-dev/integration/blob/9c170864c87fa8fb9bdf562f962c718436314949/docs/account-create-service-e2e.md)(2026-11-30, 격리 9개 시나리오)를 연결했다. 운영 인계는 별도다.
두 metadata GET의 명시 TLS Main·실제 Core callback fixture는 [새 검증](OWNER_QUERY_RUNTIME_VERIFICATION.md)을 따른다. 운영 인계는 별도다.
[Core 일반 Main16개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_MAIN_VERIFICATION.md)·[snapshot 교체/fleet13개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_ROTATION_VERIFICATION.md)를 후속 격리 수용했다. 같은 build의 trust 구성 세대 검증이며 실제 secret/회원/DB/단일 writer/운영 인계는 별도다. PCP-01~12 전체·운영 조건을 일괄 완료 처리하지 않는다.
제품 정책은 Context, 설계 작성/결정/미결 조건은 [준비도](DESIGN_READINESS.md), 업무 자료는 [읽기 지도](../docs/design/README.md)를 따른다.
설계/PR merge·기존 기술 CI를 실제 새 업무 구현/배포·운영 수용으로 해석하지 않는다.

Account 목록의 [ADR-087 HTTP/위임 채택 적용](../docs/design/account-list-http-review.md)·[source/정책 기록](ACCOUNT_LIST_HTTP_REVIEW.md)에 AL-P01~04를 확정 반영했다. 기존 audience·목록 전용 scope/operation과 입력/가시성·응답 상한은 채택됐으나 [wire/consumer schema](../docs/design/account-list-wire-contract.md)는 정적으로 반영했다. [목록 capability 검증](ACCOUNT_LIST_HTTP_VERIFICATION.md)의 Go profile·admission·HTTP/DTO·실제 PostgreSQL 연결은 격리 구현했다. Core 목록 issuer/authority·relay와 양쪽 Main 선택/수명은 구현했다. [새 Main 검증](ACCOUNT_LIST_RUNTIME_VERIFICATION.md) 이후 [일반 Main16개·snapshot8개 실제 수용](ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)을 각각 연결했다. 실제 Web UI·전체 AL-A·성능/운영은 별도다. 기존 단건 scope·runtime 범위는 유지한다.

[ADR-091 Import 생성 Tx·현재 Session 읽기](IMPORT_CREATE_AUTHORITY_VIEW_VERIFICATION.md)를 [격리 내부 POST](IMPORT_CREATE_HTTP_VERIFICATION.md)에 연결했다. [Go Main 선택·종료](IMPORT_CREATE_RUNTIME_VERIFICATION.md)까지 연결했다. [Core 공개 POST 중계](https://github.com/refinvest-dev/core-api/pull/176)와
[격리 서비스 E2E](https://github.com/refinvest-dev/integration/pull/75)가 병합됐다. 운영 이관과 레거시 키 호환 수용은 후속이다.
[ImportSession 단건 조회](IMPORT_SESSION_QUERY_VERIFICATION.md)는 in-process Query와 실제 PostgreSQL 검증을 연결했다.
[ADR-092 내부 GET과 Go Main 선택](IMPORT_SESSION_GET_VERIFICATION.md)을 실제 PostgreSQL 및 TLS 권위 fixture로 검증했다.
[Core 위임·중계](https://github.com/refinvest-dev/core-api/pull/178)와 [격리 서비스 E2E](https://github.com/refinvest-dev/integration/pull/76)도 병합됐다.
[ADR-093 Book의 ImportSession 목록](IMPORT_SESSION_LIST_QUERY_VERIFICATION.md)은 in-process Query와 PostgreSQL Reader를 연결하고
동일 스냅샷 경합과 큰 페이지를 격리 검증했다. [목록 전용 권위·내부 GET](IMPORT_SESSION_LIST_HTTP_VERIFICATION.md)을 격리 구현하고 TLS 응답·heap을 계측했다.
[목록 JSON 크기 검증](IMPORT_SESSION_LIST_JSON_SIZE_VERIFICATION.md)에서 이스케이프 확대를 줄이고 100개 페이지의 바이트·토큰을 비교했다.
[Go Main 목록 선택](IMPORT_SESSION_LIST_RUNTIME_VERIFICATION.md)과 [Core 공개 중계](https://github.com/refinvest-dev/core-api/pull/184)를 연결했다.
[서비스 E2E](https://github.com/refinvest-dev/integration/blob/9c170864c87fa8fb9bdf562f962c718436314949/docs/owner-query-service-e2e.md#book의-importsession-목록-get)(2026-12-03, 격리 8개 시나리오)를 연결했다. 운영 예산 확정은 후속이다.

## 현재 진행: 설계 재검토와 기능별 격리 구현

주요 업무의 Domain·Use Case/API·저장/Worker·Port/SQL·수용 계획은 작성/리뷰돼 있다.
[CreateAccount](ACCOUNT_CREATION_VERIFICATION.md)·[CreateBook 검증](BOOK_CREATION_VERIFICATION.md)의 명시 범위에서 생성/replay 경로를 구현했다. 다음 범위는 관련 미결 정책/계약·기술/운영 조건을 구분해 선택하며 다른 업무/HTTP/운영 연결로 자동 확대하지 않는다.
[설계 준비도](DESIGN_READINESS.md)에서 현재 상태를 확인한다. [ListAccounts 범위](../docs/design/account-list-implementation.md)의 Application/Reader·동일 snapshot·실제 PostgreSQL/취소 검증은 [목록 검증 기록](ACCOUNT_LIST_VERIFICATION.md)에 둔다. [ListBooks/GetBook metadata 정책](BOOK_METADATA_POLICY_REVIEW.md)은 ADR-083으로 채택됐다. [Book metadata 검증](BOOK_METADATA_VERIFICATION.md)에 따라 read Guard/GetBook 정합화·ListBooks/SQL·read matrix·생성/replay 경계를 격리 구현/검증했다. 실제 authority/HTTP·Core consumer·운영 수용은 별도다.

## Account/Book 검토의 현재 판정

[Domain](../docs/design/account-book-domain.md)·[Use Case](../docs/design/account-book-usecases/README.md)·[저장/Tx](../docs/design/account-book-storage/README.md)·[판정표](../docs/design/account-book-decisions.md)는 작성됐다.
아래 실제 구현 표와 ADR-074/075·현재 write Guard/Store·DB 인계의 미결 조건을 구분한다. 문서 작성은 해당 정책 채택/실제 업무 수용이 아니다.

## main 계약·smoke 복구 확인

과거 sync/smoke·복구 결과는 [환경 인계 기록](ENVIRONMENT_HANDOVER_REVIEW.md)·[Import 전파 기록](IMPORT_CONTRACT_PROPAGATION_REVIEW.md)의 정확 source/SHA로 확인한다.
당시 미병합 PR/실패·성공을 현재 snapshot 상태나 Go 업무 E2E 결과로 일반화하지 않는다. 최신 전파는 해당 작업에서 다시 확인한다.

## 읽기와 상태 구분

제품 채택/미채택은 Context 정본, Go 구현 방향은 관련 ADR/규약, 실제 코드/실행은 아래 source와 증적을 확인한다.
문서 예제·정적 schema·국소 관측·격리 기술 실험·실제 업무/운영은 서로 다른 증거다. [26번 표기](../docs/architecture/26-test-reference-docs.md)를 따른다.
과거 단계별 진행 안내의 최신 대체 경로는 [설계 지도](../docs/design/README.md)·[준비도](DESIGN_READINESS.md)다.

## 구현·미구현

| 영역 | 현재 사실 | 남은 일/증적 |
|---|---|---|
| API/Worker runtime | cmd/bootstrap/config/logging·probe·drain/join 구현 | 업무 HTTP·job의 범위는 아래 행을 따른다. 배포·부하 검증 |
| API endpoint | Main은 기본 health-only. 명시 TLS 모드의 runtime 파일에서 Account/Book 단건·목록·생성, Book/Account/Raw-only 삭제 접수, ImportSession 생성·단건·목록·업로드·검증 접수, Normalization artifact grant를 각각 선택한다. ImportSession 삭제 접수도 [선택 항목](IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)이며 Core 중계와 서비스 E2E를 연결했다(아래 ImportSession 삭제 행). operation마다 수용 수준이 다르며 아래 업무 행을 따른다(단건 fixture11개와 Account 목록의 별도 Main/snapshot 증거 포함) | [Main/서비스 검증](OWNER_QUERY_RUNTIME_VERIFICATION.md). Core 일반 Main/fleet 한정 후속 수용 완료. 실제 신뢰/회원/DB·운영 활성화는 별도 |
| Worker | 기본 live 200/ready 503 standby. 명시 모드를 하나씩 선택한다: [raw-upload-recovery](../docs/architecture/16-runtime-foundation.md#raw-upload-recovery-worker), [삭제 네 모드](../docs/architecture/16-runtime-foundation.md#삭제-worker)(`book-deletion`·`account-deletion`·`raw-artifact-deletion`·`import-session-deletion`), [`normalization`](NORMALIZATION_WORKER_VERIFICATION.md). 모두 격리 검증 범위다 | 운영 role·mount·DDL 인계, 실제 Compute·저장소를 사용하는 모드별 운영 수용 |
| DB Tx | production Runner/Scope·Account/Book 격리 binding/원자 생성 | 실제 UNKNOWN 장애 복구/전체 writer·운영 retry |
| Account/Book | ownerquery·Domain 모델 + [CreateAccount](ACCOUNT_CREATION_VERIFICATION.md)·[CreateBook/Tx Store·replay](BOOK_CREATION_VERIFICATION.md) 격리 구현 | 생성의 Core 권위·HTTP는 [Account](https://github.com/refinvest-dev/integration/blob/9c170864c87fa8fb9bdf562f962c718436314949/docs/account-create-service-e2e.md)·[Book](https://github.com/refinvest-dev/integration/blob/9c170864c87fa8fb9bdf562f962c718436314949/docs/book-create-service-e2e.md) 서비스 E2E까지 연결했다. 전체 writer·운영 복구 예산·기존 DB 인계는 후속 |
| Account 목록 | 기존 Query/Result·Tx-bound Reader에 목록 전용 profile/권한·authority binding·strict query·bounded DTO와 별도 module capability 연결 | [Application/PG](ACCOUNT_LIST_VERIFICATION.md)·[HTTP/TLS/PG](ACCOUNT_LIST_HTTP_VERIFICATION.md); [Main 선택/수명](ACCOUNT_LIST_RUNTIME_VERIFICATION.md)·[일반 Main16개·snapshot8개 실제 수용](ACCOUNT_LIST_SERVICE_ACCEPTANCE.md)을 각각 연결했다. 실제 Web UI·전체 AL-A·성능/운영은 별도다. 대량 count/offset 성능은 미완료 |
| Book metadata/목록 | ADR-083 GetBook read Guard·작은 ListBooks Query/Result·parent/items/count 동일 statement·삭제 proof·Tx-bound 조립 구현 | [격리 검증](BOOK_METADATA_VERIFICATION.md); GetBook은 명시 Main/서비스 fixture 수용, [ListBooks admission/HTTP](BOOK_LIST_HTTP_VERIFICATION.md)의 Book 전용 profile/permission·strict parser/encoder·실제 TLS/PG를 격리 구현. [Main 선택/공통 종료](BOOK_LIST_RUNTIME_VERIFICATION.md)와 [Book 목록 실제 수용](BOOK_LIST_SERVICE_ACCEPTANCE.md)을 연결했다. 남은 BL-A·실사용 소비자·성능/운영 조건은 수용 표를 따른다 |
| 분석 입력 생성(F1) | 발행된 V2 Revision의 page 단위 읽기 contract와 Analysis의 `InternalAnalysisConfig`·`AnalyticsInputIdentityV1`·두 입력 파일 writer를 [격리 구현](ANALYSIS_INPUT_VERIFICATION.md)했다. Main·HTTP·Worker·migration에는 연결하지 않았다 | Compute main `4da0c9a`의 입력 검증·Metric 계산 함수는 만든 파일을 받는다([F1-A04](ANALYSIS_INPUT_VERIFICATION.md#f1-a04-compute-입력-검증)). job API·Worker 경유와 배포는 확인하지 않았다. artifact 저장·grant, Compute 제출, 결과·조회, V2 선택, 대형 Revision 비용은 후속 |
| 삭제의 Analysis Run 정리 | Session·Book·Account 삭제가 발송한 적 없는 Run·Dispatch를 지우고 key를 폐기하는 [격리 구현](ANALYSIS_RUN_DELETION_VERIFICATION.md). 보낸 Run과 입력 파일의 정리는 아래 U4가 더했다. 삭제 접수·Worker가 `migrations/analysis/0004`·`0005`도 요구한다 | 격리 PostgreSQL에서 세 삭제 완료·접수 경합·rollback을 확인. migration 적용 환경 없음. integration 삭제 E2E의 migration 목록 갱신, 결과 삭제는 후속. 폐기 key의 차단 기간은 [ADR-102 보충](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md)(2026-12-24)이 `P180D`로 정했고 기간 관리·정리는 후속 |
| Analysis 접수·Run 저장 | ADR-102의 접수 Tx(권위·owner/삭제·key·기존 Run·신규 조건), Run·Dispatch·key 저장, `analyticsVersionSetHash`·`analysisLogicalKey`와 시작 설정을 [격리 구현](ANALYSIS_ADMISSION_VERIFICATION.md)했다. Main·HTTP·Worker에 연결하지 않았고 migration을 적용한 환경은 없다 | 격리 PostgreSQL에서 동시 접수·key 충돌·실패 뒤 새 Run·commit 결과 불명·삭제 경합을 확인. Main 선택·Core 중계, Worker·결과, Auth의 Member 잠금 함수, V2 활성화는 후속 |
| Analysis 조회·owner HTTP | ADR-102의 상태·목록 조회와 접수를 포함한 세 operation의 내부 HTTP, operation별 위임 scope를 [격리 구현](ANALYSIS_HTTP_VERIFICATION.md)했다. 기본 Main과 runtime 설정에 연결하지 않았다 | 격리 PostgreSQL·TLS에서 `404`·`410`·차단 제외·정렬·한 snapshot을 확인. `COMPLETED` 표현은 결과 column이 없어 `500`, 실제 Core 위임·권위·운영 수용은 미확인. [ADR-106](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md)이 2026-12-24 결과 조회 1차(`getTradingReview`·`getBehaviorMetric`·`listReviewUnits`·`getReviewUnit`)를 채택했다. 결과 수신·보존과 네 조회는 미구현이며, 구현·실제 수용 전에는 접수를 열지 않는다. [ADR-102 보충](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md)(2026-12-24)은 `analysisConfig`의 property 누락·초과·타입 불일치·`null`을 `400 REQUEST_INVALID`로 정했고 [구현](ANALYSIS_ADMISSION_VERIFICATION.md#요청-모양과-값의-뜻)도 `400`이다 |
| Analysis 입력 artifact·준비 Worker 설계 | **설계만 작성했다.** [D8 입력 artifact 저장·grant·정리](../docs/design/analysis-worker/input-artifact-storage.md)와 [D9 준비 기한·lease·재시도 예산](../docs/design/analysis-worker/preparation-deadline-and-leases.md)이 선택지·권장안·근거·Context 질문과 구현 후속 단위 초안(U1~U5, 수용 기준 AIW-A01~33)을 담는다. Context 질문 C1~C6은 ADR-105가 정했다. U1~U5를 아래 행에서 구현했다 | 설계는 구현과 정책 채택이 아니다. lease·한도 기본값 확정, `CREATE_HELD` 운영 절차는 후속 |
| Analysis 입력 준비·저장·binding(U1) | 접수한 Run의 두 입력 파일 생성, 암호화 파일 저장소, Revision 파일 행·Run binding(`analysis/0007`), 자기 치유·크기 한도를 [격리 구현](ANALYSIS_INPUT_STORE_VERIFICATION.md)했다. Main·HTTP·Worker에 연결하지 않았고 migration을 적용한 환경은 없다 | 격리 PostgreSQL·파일 시스템에서 중단·commit 유실·동시 준비·삭제 경합을 확인(AIW-A05의 남은 순서는 U4에서 확인). claim·Compute·실패 저장은 아래 U3, 삭제 연동은 U4. 활성화 불가 |
| Analysis 입력 grant(U2) | 두 입력 파일의 단일 사용 grant 발급·교환, grant table(`analysis/0008`), 분석 전용 API route·설정(기본 꺼짐)을 [격리 구현](ANALYSIS_INPUT_GRANT_VERIFICATION.md)했다. 발급하는 소비자는 없고 migration을 적용한 환경은 없다 | 격리 PostgreSQL·TLS API process와 Compute 입력 읽기 함수(로컬)에서 확인(AIW-A10은 attempt token 미실행). attempt token 대조·send fence는 아래 U3, 삭제 연동은 U4가 더했다. 활성화 불가 |
| Analysis claim·lease·create 제출(U3) | 접수한 Run의 선점, 파일 준비 호출, send fence와 Compute Analytics job create, 응답 해석·UNKNOWN 보류·준비 기한·실패 저장, `analysis/0009`를 [격리 구현](ANALYSIS_SUBMISSION_VERIFICATION.md)했다. tick을 돌리는 Worker는 아래 U5 행이며 migration을 적용한 환경은 없다 | 격리 PostgreSQL과 test용 TLS Compute에서 확인. 실제 Compute job API 확인은 U5 행. poll·결과, `CREATE_HELD` 운영 절차 전 활성화 불가. 절차의 규칙은 [ADR-105 보충](https://github.com/refinvest-dev/context/blob/3106d565351e86084a2609de497b1db5658e7e19/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md#사람이-확인하는-두-경우)(2026-12-24)이 정했고 구현은 후속 |
| Analysis 삭제 연동(U4) | Session·Book·Account 삭제가 입력 파일·binding·grant를 지우고, Compute에 보낸 Run은 `deleteTradingAnalyticsRuntime`의 `ABSENT` 확인 뒤 지운다(`analysis/0010`). [격리 구현](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md). **삭제 Worker 모드는 `{prefix}ANALYSIS_INPUT_ROOT`와 `analysis/0007`~`0010`이 없으면 쓸 수 없다**(Raw-only 제외) | 격리 PostgreSQL·파일·test용 TLS Compute에서 확인. 실제 Compute의 삭제 `ABSENT`는 U5 행에서 확인. integration 삭제 E2E의 설정·migration 갱신, `409` 운영 처리는 후속. 결과 삭제는 U8 행 |
| Analysis Worker 모드(U5) | 기본 off인 `analysis` Worker 모드가 입력 준비·create 제출 loop와 임시 파일 sweep을 돌리고 운영 경보 log를 남긴다. [격리 구현](ANALYSIS_WORKER_VERIFICATION.md)이며 분석 접수는 열지 않았다 | 로컬 Windows에서 실제 Compute process(TLS)로 접수→job `PENDING`→입력 1회씩 fetch→`COMPLETED`, 삭제 Worker의 `ABSENT`를 확인. integration 서비스 E2E·CI의 실제 Compute·운영 배포는 없다. poll·결과, 접수의 Main 선택, `CREATE_HELD` 절차, 기본값 확정은 후속 |
| Analysis poll·terminal 반영(U6) | `SUBMITTED` job의 status 조회·대조, `FAILED`·`CANCELLED` 반영, `RESULT_READY` 인계, 판정 불가 job의 `POLL_HELD`, `analysis/0011`을 [격리 구현](ANALYSIS_POLL_VERIFICATION.md)했다. tick을 돌리는 Worker는 없고 migration을 적용한 환경은 없다. **이 변경부터 `analysis` Worker 모드의 제출도 `0011`이 필요하다** | 격리 PostgreSQL과 test용 TLS Compute에서 APG-A01~A06 확인. 실제 Compute status, grant 갱신·재시도·취소(U7), 결과 수신·발행(U10·U11), Worker 연결(U12), C7은 후속. 활성화 불가 |
| Analysis 결과 저장·삭제 확장(U8) | 결과·ACK 저장 schema(`analysis/0012`), Book의 최신 분석 포인터(`tradingrecord/0012`), Session·Book·Account 삭제의 결과·ACK·포인터 정리와 부재 확인, 보낸 `COMPLETED` Run의 보류 해제를 [격리 구현](ANALYSIS_RESULT_STORAGE_VERIFICATION.md)했다. **결과를 쓰는 code는 없다.** migration을 적용한 환경은 없다. **Raw-only를 뺀 삭제 Worker 모드는 두 migration이 없으면 삭제를 실행하지 못한다** | 격리 PostgreSQL·파일·test용 TLS Compute, SQL로 만든 결과로 ARP-A01·A02 확인. 완료 표현(U9), 수신·발행(U10·U11), integration 삭제 E2E의 migration 갱신은 후속. 활성화 불가 |
| Analysis poll·결과·조회 설계 | **설계 문서다.** [D13 poll·grant 갱신·재시도](../docs/design/analysis-worker/poll-grant-and-retry.md), [D14 결과 수신·보존·발행·ACK·결과 삭제](../docs/design/analysis-worker/result-publication-and-ack.md), [D10 결과 조회](../docs/design/analysis-worker/result-reads.md)가 구현 후속 단위 U6~U14와 수용 기준(APG·ARP·ARQ)을 담는다. 이 중 U6과 U8은 따로 적은 행에서 구현했다 | 설계는 구현이 아니다. 지금 Go에는 grant 갱신·결과 수신·발행·결과 조회가 없고 poll은 Worker에 연결하지 않아, 배선된 경로에서는 job이 생긴 Run이 `RUNNING`에 머문다. Context 질문 C7~C9가 남는다. 활성화 불가 |
| Application Tx 가독성 | 생성 세 흐름의 createOrReplay·Account/Book validateInserted와 Tx 경계/준비 분리. 생성/목록의 withTx 명명 | [적용/회귀](APPLICATION_TX_FLOW_VERIFICATION.md). Runner/Port/SQL·공개 API·Tx 개수 유지, 결과 반환형 Tx/자동화 미도입 |
| 모듈 조립 정책 | [ADR-0004](../docs/adr/0004-explicit-module-composition.md) 명시적 DI·root 공개 API/internal composition·기능별 파일·수명 확정 | [정책 검토](COMPOSITION_POLICY_REVIEW.md) 후 [기존 TR 조립 이전/회귀](COMPOSITION_REFACTOR_VERIFICATION.md) 적용. 새 DI 도구·HTTP/Worker·DB 동작 활성화 없음 |
| 기능 package 시범 | [ADR-0008](../docs/adr/0008-feature-packages-within-a-module.md) 규칙과 `internal/architecture` 직접 import 금지/허용 사례 | 삭제 Use Case·Store 계약·PostgreSQL/Compute adapter·HTTP handler와 조립을 `tradingrecord/deletion`으로 옮기고 호출을 전환했다. 위임·권위 확인과 결합하는 생성자는 root와 `internal/composition`에 남긴다. 정규화 Worker tick·읽기 grant도 `tradingrecord/normalization`으로 옮겼다. Import의 Use Case·Port·PostgreSQL adapter·pin 공급 adapter·HTTP handler와 조립은 `tradingrecord/importing`으로 옮겼다. Account·Book 단건·목록 조회는 `tradingrecord/ownerread`로 옮겼다. Account 생성은 `tradingrecord/account`, Book 생성은 `tradingrecord/book`으로 옮겼다. 분석 입력이 쓰는 revision 조회와 위임·권위 연결은 root와 `internal`에 남아 있다. Analysis의 삭제 참여와 분석 입력 생성은 `analysis/deletion`과 `analysis/input`으로 옮겼고, 입력 저장·binding은 `analysis/preparation`에 두었다. `tradingrecord`의 공유 ID·상태·버전·원본 파일 값을 분리하고 `Session`을 `importing/internal/domain`으로 옮겼다. 삭제·Import·조회가 `Book`에 기대던 부분은 `bookstate`와 각 기능의 값으로 분리하고 `Book`을 `book/internal/domain`으로 옮겼다. 다른 기능이 `Account`에 기대던 부분도 `accountstate`와 `AccountParent`로 분리하고 `Account`를 `account/internal/domain`으로 옮겼다. 정규화의 결과 검증 규칙은 `normalization/internal/domain`으로 옮기고, Import와 공유하는 Run 형식은 `internal/domain/normalizationrun`에 남겼다([Domain 이전](../docs/adr/0008-feature-packages-within-a-module.md#domain-이전)) |
| Import pin 확정 정책 | [ADR-085 적용](../docs/design/import-pin-policy-adoption.md)의 신규 JCS projection·초기 Normalizer/Reconstruction·terms snapshot·같은 Tx의 원 출처/실패 확정 | [검토 기록](IMPORT_PIN_POLICY_ADOPTION.md). [신규 vector](IMPORT_PIN_VECTOR_REVIEW.md)의 독립 검증·[원 출처/terms 논리 계약](../docs/design/import-pin-provenance-storage.md)은 작성. [물리 저장/Tx·공급 설계](IMPORT_PIN_STORAGE_REVIEW.md)는 기술 우선안. Go consumer·선택 SQL/provider의 후속 격리 구현은 아래 개별 행을 따른다. 실제 Compute consumer·전체 FK/SQL·실제 artifact/trust/build/report 공급·legacy/운영 수용은 미실행 |
| Import pin 공급 계약 | [payload Schema/예산](../docs/design/import-pin-supply-contract.md)·[release 외부 신뢰/검증](../docs/design/import-pin-release-verification.md) 고정 | [합성 fixture/정적 회귀](IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md) 수행. Go 전체 공급 검증/provider는 아래 행에서 격리 구현. 실제 승인 artifact·측정 실행물/지원 report·DB/legacy/운영 수용은 미실행 |
| Import pin 설치/승인 | [ADR-0005](../docs/adr/0005-protected-import-pin-installation.md)·[설치 정책](../docs/design/import-pin-installation-policy.md) 확정. local read-only 공급·exact 승인 record/예산·실제 build·receipt/실패/교체 경계 | [정책 검토](IMPORT_PIN_INSTALLATION_POLICY_REVIEW.md). installer/decoder/verifier는 아래 행에서 격리 구현. 실제 승인 공급/보호 설정·runtime/운영은 미실행 |
| Snowflake state 정책 | [ADR-0006](../docs/adr/0006-explicit-snowflake-state-provisioning.md)·[35번 계약](../docs/architecture/35-snowflake-allocation-lifecycle.md) 채택. Next 기존 row·missing ErrState·명시 초기화/seed 분리 | [정책 리뷰](SNOWFLAKE_LIFECYCLE_POLICY_REVIEW.md)·[구현 검증](SNOWFLAKE_ALLOCATION_VERIFICATION.md). 정상 Next INSERT 제거·명시 fixture·소비자 오류/replay, 실제 PostgreSQL commit 실패/rollback 확인. 실제 seed/권한/restore는 별도 |
| Import pin 명시 bootstrap 준비 | [36번](../docs/architecture/36-import-bootstrap-preparation.md). 전용 typed config/.env·유한 startup parent/child·root 조립·borrowed pool | [격리 검증](IMPORT_PIN_BOOTSTRAP_VERIFICATION.md). 준비 Context 종료/파일 이동 뒤 신규 Create/원 replay·현재 Guard, 실패 시 nil capability/borrowed pool 보존. [Import Main의 startup/readiness](IMPORT_CREATE_RUNTIME_VERIFICATION.md)에서 정식 조립 경로 확인 |
| Startup/운영 활성화 정책 | [ADR-0007](../docs/adr/0007-capability-startup-and-activation.md) 채택. 단일 설정/유한 parent·소유 cleanup·미공개 실패·readiness/요청 권위 분리 | [정책 검토](RUNTIME_ACTIVATION_POLICY_REVIEW.md)·[health-only Main 구현/검증](STARTUP_LIFECYCLE_VERIFICATION.md). Settings 공유·단일 startup/pool/handler/listener·실패 정리 적용. [Windows 비교/진단](WINDOWS_LISTENER_DIAGNOSTIC.md)에서 변경 전 10014와 현재 Main listener/10014를 확인, 안전한 stage/OS 로그 추가. Windows 유발 구성요소와 운영 활성화 수용은 후속 |
| Import pin runtime gate | [확정 연결 정책/IRT-G01~05](../docs/design/import-pin-runtime-integration.md)·[초기 source 리뷰](IMPORT_PIN_RUNTIME_READINESS_REVIEW.md) | ADR-0006 정상 Next 및 위 전용 설정/준비는 격리 구현. [Go Main](IMPORT_CREATE_RUNTIME_VERIFICATION.md)에 승인 공급을 연결. 실제 승인/build/report·Core 권위와 공개 중계 수용·DB/registry/seed/권한/restore는 후속 |
| Import pin local installer | [34번 격리 구현](../docs/architecture/34-import-pin-installer.md). local SHA 파일·승인 Schema/strict decode·exact whole-set 비교·FD/handle 기준 no-follow 접근 | [1371 전체 pass·Windows junction/정리·IPI별 범위](IMPORT_PIN_INSTALLER_VERIFICATION.md). 실제 승인 권위/build/report·보호 설치·runtime/HTTP/운영은 별도 |
| Import pin 공급 provider | [33번 격리 구현](../docs/architecture/33-import-pin-provider.md). 전체 Schema/예산/참조 closure·모든 profile/actual terms·외부 build/report 검증, immutable 선택·명시적 root 준비 | [802 TR/1312 전체 pass·fuzz/정적 검사](IMPORT_PIN_PROVIDER_VERIFICATION.md). synthetic authority·전용 PostgreSQL Create 연결까지. 실제 승인 release/build/report·installer/env·HTTP/운영은 별도 |
| Import pin Go identity | [신규 N/R-only identity 격리 구현](../experiments/importpinidentity/README.md). 정본 oracle/UTF-16 canonical/세 hash·byte/depth/Unicode 검사 | [110 pass/94.7%·fuzz/architecture/build/vet](IMPORT_PIN_IDENTITY_VERIFICATION.md). runtime/provider·legacy/DB 연결은 별도. Origin SQL 후속은 다음 행/IPS별 검증 기록을 따름 |
| Import pin 값/Native binding | [31번 격리 구현](../docs/architecture/31-import-pin-values.md). PinnedValues/NativeOrigin/PreparedSelection·복사/원문·selected binding·모듈 내 N/R hash | [175 pass·fuzz·실제 IPC 범위](IMPORT_PIN_VALUES_VERIFICATION.md). 값의 초기 검증 기록. 후속 Create/Store 연결은 아래 Native 행을 따르며 실제 전체 Schema/trust/승인은 별도 |
| Native Import Create/Store | [32번 격리 연결](../docs/architecture/32-import-native-admission.md). PreparedSelection·원 receipt·Origin/archive 동일 Tx·Complete 원 binding·실패 replay-only | [716 pass/PG 66·실제 IPC별 범위](IMPORT_NATIVE_ADMISSION_VERIFICATION.md). Native in-process만 연결. 실제 승인 provider·migration/legacy·전체 Create TCP 장애·HTTP/운영은 별도 |
| Import pin 소비자 계약 | [Go 내부 계약 확정](../docs/design/import-pin-consumer-contract.md). 준비/읽기 값 분리·Insert/Complete binding·준비 실패 replay-only/miss rollback·오류 경계 | [정책 확정 당시 source/IPC 계획](IMPORT_PIN_CONSUMER_POLICY_REVIEW.md). 값 구현/현재 IPC별 상태는 위 항목을 따름. Native Store 격리 연결은 위 행을 따름. 실제 provider/운영 미연결 |
| Import pin Origin SQL | [test-only PostgreSQL 원자성/경합 실험](../experiments/importpinorigin/README.md), FK·bytes·rollback·원 receipt/GC 일부 검증 | [초기 42 pass·IPS](IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)·[후속 54 pass/실제 UNKNOWN 복구](IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md). retained fixture의 원 fence/조회 miss·deadline 검증. 실제 legacy/Compute/복원·수명/전체 writer·운영은 미검증. 후속 소비자 계약/다음 구현 범위는 위 항목 참조 |
| Import pin 지원 후보/inventory | [지원 후보·격리 구현 순서](../docs/design/import-pin-support-candidate.md)·[보호된 legacy 조사 절차](../docs/design/import-pin-legacy-inventory.md) 정리 | [source probe/기존 Compute 62개·read-only 로컬 집계/SQL guard 8개](import-pin-readiness/README.md) 수행. 승인 전체 catalog/build/report·실제 인계 target/행별 proof는 미확정. Go identity 격리 구현은 후속 행/검증 기록을 따름 |
| Import pin provider/legacy | [ADR-0003](../docs/adr/0003-manifest-backed-import-pins.md)의 불변 manifest 공급·승인/legacy 읽기 규칙 채택 | [상세 설계](../docs/design/import-pin-provider.md)·[재검토](IMPORT_PIN_PROVIDER_REVIEW.md). [파일 계약/구조 Schema](../docs/design/import-pin-manifest.md)·[bridge/hash 조사](../docs/design/import-pin-compute-mapping.md)는 작성/정적 검증. 정본 component vector/공급 Schema는 고정/정적 검증했다. provider 격리 구현은 위 행을 따른다. 실제 승인 manifest·legacy DB inventory/decoder는 미구현/미실행 |
| Import 생성/원 replay | [신규 RECEIVED Domain](../docs/architecture/29-import-session-creation-model.md)·[Application/Tx Store·codec·조립](../docs/architecture/30-import-creation-admission.md)·현재 parent Guard·Insert/Complete 원자성 구현 | [기본 저장 검증](IMPORT_CREATION_VERIFICATION.md)과 [격리 HTTP·COMMIT 응답 유실 검증](IMPORT_CREATE_HTTP_VERIFICATION.md). [Main 검증](IMPORT_CREATE_RUNTIME_VERIFICATION.md) 연결. Core 권위·중계와 [서비스 E2E](https://github.com/refinvest-dev/integration/pull/75)는 연결했다. 실제 승인 registry·전체 Restore와 writer/carrier·이관 수용은 후속 |
| 전반 가독성 | 기존 Go 112개 파일의 의미 단위 줄바꿈·조건/literal/callback·선언 배치 정리 | [검증 기록](CODE_LAYOUT_REFACTOR_VERIFICATION.md): 전체 129개 파일의 struct 필드 정규화 후 AST 일치·literal/주석 보존, 전체 로컬 회귀. 업무/HTTP 범위 확대 없음 |
| 구조/Reader 경로 | Aggregate 자체 private field·account_wiring·Application/DB/통합 테스트 재배치. Reader는 ownerread/internal/adapter/postgres | [구조 회귀](ACCOUNT_CREATION_VERIFICATION.md#구조-리팩터링-회귀-검증) 범위, 기존 HTTP/운영 조건 유지 |
| Import Artifact 등록 | [검증된 Object의 DB 채택](../docs/design/importing-storage/artifacts-publication-and-ack.md#artifact-등록의-격리-구현)·원 키/slot 재호출·Session row version 원자 저장. 실제 PostgreSQL에서 Book 삭제 경합·rollback·commit 응답 유실 검증 | 전용 Member 권위·multipart·HTTP/Main·고아 후보 재조정은 아래 로컬 업로드 행, Validate·Raw-only·Session 삭제 writer는 각 행에서 구현했다. 운영 인계는 후속 |
| Import 검증 접수 | ADR-099 채택 뒤 [Go 접수 설계](../docs/design/import-validate-admission.md)를 작성했다. 순수 계산(identity·hash·키·Run 초기값)만 [도메인으로 구현](IMPORT_VALIDATE_NORMALIZATION_DOMAIN_VERIFICATION.md)하고 Core 실행 출력의 고정 vector로 검증했다. 접수 Use Case와 접수 전용 Store·Runner 조립은 [격리 구현](IMPORT_VALIDATE_ADMISSION_VERIFICATION.md)했고 fake Store 단위 테스트로 검증했다. PostgreSQL 통합 테스트는 CI 통과(Linux, `-race`, 필수 PostgreSQL)했다(PR #233, Raw-only 삭제와의 두 commit 순서는 PR #235). 내부 HTTP·위임·명시 Main 선택(`importValidateEnabled`, 기본 off)은 [격리 구현](IMPORT_VALIDATE_HTTP_VERIFICATION.md)했다. 단위·selector 테스트와 PostgreSQL HTTP 통합 테스트(CI 통과(Linux, `-race`, 필수 PostgreSQL), PR #234)는 통과했다. Context의 [Member 잠금·권한 리뷰 후보](https://github.com/refinvest-dev/context/pull/112)에 따라 Core Auth(PR #203)와 Core 공개 POST 중계(PR #204, 기본 비활성)를 병합했다. [서비스 E2E](https://github.com/refinvest-dev/integration/pull/92)(로컬 Windows, 합성 pin catalog)는 12개 검사를 통과했고, Core scheduler는 Core의 Raw 저장소·키를 Go와 공유한 조건에서만 Go 접수 Run을 끝까지 처리했다 | Normalization Worker·결과 발행([Go 인수 설계](../docs/design/normalization-worker/go-takeover-plan.md))은 S1~S6 격리 구현과 [서비스 E2E](https://github.com/refinvest-dev/integration/pull/93)까지이고 Retry는 미구현이다. Worker의 운영 활성화 전에는 중계를 켜지 않는다. 저장소 결정(Context PR #113)·후보 이름과 설정 key의 채택, 실제 승인 catalog, Auth DDL 운영 적용·운영 인계는 후속 |
| Import 로컬 업로드 | [RIA1 암호화·검증·등록](../docs/design/importing-storage/artifacts-publication-and-ack.md#로컬-artifact-업로드의-격리-구현), [등록 Tx의 Member 잠금](IMPORT_ARTIFACT_UPLOAD_MEMBER_VERIFICATION.md)과 [ADR-095 내부 HTTP 및 Go Main](IMPORT_ARTIFACT_UPLOAD_HTTP_VERIFICATION.md#main의-활성화와-종료). 실제 PostgreSQL 및 TLS 권위 fixture에서 명시 활성화·보호 키 공급·drain을 확인했다 | [미결 후보 재조정](../docs/design/importing-storage/artifacts-publication-and-ack.md#프로세스-중단-뒤-후보-재조정)은 Worker 전용 모드까지 연결했다. [Core 중계](https://github.com/refinvest-dev/core-api/pull/190)와 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/9c170864c87fa8fb9bdf562f962c718436314949/docs/import-artifact-upload-service-e2e.md)(2026-12-06, Windows 격리의 정상·장애 시나리오)를 연결했다. 운영 Auth SQL·Worker·키·파일시스템·과거 Object 인계와 최대 동시성 측정은 후속 |
| Raw-only 삭제 | [ADR-098 접수 Store](RAW_ARTIFACT_DELETION_ADMISSION_VERIFICATION.md)와 [실행 Store](RAW_ARTIFACT_DELETION_EXECUTION_VERIFICATION.md)를 격리 구현했다. PostgreSQL에서 선점·lease·재시작·고정 Run 증거와 COMPUTE_RUNTIME 체크포인트를 검증했다. [Compute HTTP 연동](RAW_ARTIFACT_DELETION_COMPUTE_VERIFICATION.md)을 HTTPS fixture와 연결했다. [TEMPORARY_COPIES 증거 저장](RAW_ARTIFACT_DELETION_COPIES_VERIFICATION.md)은 사본별 계획·부재 저장, 기존 fenced 파일 adapter 연결과 체크포인트를 격리 PostgreSQL·임시 파일로 검증했다. [객체 단계와 RAW_OBJECTS](RAW_ARTIFACT_DELETION_OBJECTS_VERIFICATION.md)는 단계 전이·원본 부재·`RAW_KEYS`와 `COMPLETED` 판정을 같은 방식으로 검증했다. [Raw-only 삭제 Worker](RAW_ARTIFACT_DELETION_WORKER_RUNTIME.md)는 명시 모드에서 기존 요청을 `COMPLETED`까지 자동 처리하고 재시작 뒤 이어서 처리하며 기한 초과를 `FAILED`로 기록한다. Book·Account 삭제와 겹치는 경우는 [상위 의존성](../docs/design/workflow-deletion-storage/raw-artifact-parent-dependency.md)의 Book·Account `COMPLETED`까지 격리 PostgreSQL에서 검증했다. 상위가 같은 원본을 캡처해도 Raw-only 객체 정리가 진행되며, 미완료 요청은 상위를 대기시키고 완료 또는 완료된 remediation 뒤에는 해소된다. [내부 DELETE HTTP와 Main 선택](RAW_ARTIFACT_DELETION_HTTP_VERIFICATION.md)은 전용 위임 profile·ID 후준비·ADR-098 오류표를 단위 검증했다. 기본 비활성이며 PostgreSQL 통합 테스트는 CI 통과(Linux, `-race`, 필수 PostgreSQL, PR #231)했다. Core 쪽은 Context의 [Member 잠금·caller 권한 리뷰 후보](https://github.com/refinvest-dev/context/blob/7b76edadf09e0459a8212a7f6fbcca4c37b5ffae/docs/TRADING_REVIEW_RAW_DELETION_WIRE_DRAFT.md)(함수 `lock_trading_source_artifact_delete_member`, caller 권한 `artifact_delete_allowed`)에 따라 [Core Auth의 위임 profile·권한·잠금 SQL 후보](https://github.com/refinvest-dev/core-api/blob/364f5ce256a42e43f3a5a7ff1d90d66290e543ec/engineering/RAW_DELETE_MEMBER_AUTHORITY.md)(PR #200)와 [Core 공개 DELETE 중계](https://github.com/refinvest-dev/core-api/blob/af51891a5351261d889887c3d62624380ff0ee69/engineering/RAW_DELETE_RELAY.md)(PR #201, 기본 비활성)를 병합했다. [서비스 E2E](https://github.com/refinvest-dev/integration/blob/db189e74135185308f594e2bf087f3fc0cdc2849/docs/raw-artifact-deletion-main-e2e.md)(PR #91)는 실제 Core·Go Main·Raw-only Worker를 임시 PostgreSQL에서 조합해 9개 시나리오(접수·replay·Member 차단·`COMPLETED`·scope 격리 등)를 통과했다. 로컬 Windows 실행이며 Linux CI나 운영 수용이 아니다. | 실제 Compute Runtime·Storage 부재, 상위 삭제와의 접수 동시성·기한·영속 의존 증거, Ledger Revision 보존·커밋 응답 유실·409/503/504 주입·Worker 중간 중단·기한 검증(E2E 미검증), Member 잠금 함수·caller 권한 이름의 Context 채택(현재 리뷰 후보)과 Auth DDL의 운영 적용·Go role 부여, Core 삭제 Worker 중단·단일 writer 전환(ADR-097)·운영 배포·인계는 후속 |
| ImportSession 삭제 | [접수·저장과 상위 접수의 위임](IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)과 [Book·Account 실행의 위임 대조](IMPORT_SESSION_DELETION_PARENT_VERIFICATION.md), 기본 꺼진 [Session Worker 모드](IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)를 격리 구현. 접수의 [HTTP·Main 선택](IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)도 기본 비활성으로 연결했다. ADR-100의 [접수](../docs/design/workflow-deletion-storage/import-session-admission.md)·[실행](../docs/design/workflow-deletion-storage/import-session-execution.md) 설계를 작성했고, 선행 수정인 [Raw-only 객체 정리의 Session 범위](RAW_ARTIFACT_DELETION_OBJECTS_VERIFICATION.md#importsession-삭제와-겹치는-원본)와 [업로드 후보 복구의 Session tombstone](../docs/design/importing-storage/artifacts-publication-and-ack.md#프로세스-중단-뒤-후보-재조정)을 격리 PostgreSQL에서 합성 Session 행으로 검증했다. Core index는 병합됐다([core-api#210](https://github.com/refinvest-dev/core-api/pull/210)). 접수의 [Core 중계](https://github.com/refinvest-dev/core-api/blob/939b8bafdf9aaa994dc493770b17f567aeaa02bc/engineering/IMPORT_SESSION_DELETE_RELAY.md)([core-api#212](https://github.com/refinvest-dev/core-api/pull/212))와 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/96720829e100274d6db1ba0e48d3e50168b700d6/docs/import-session-deletion-main-e2e.md)([integration#94](https://github.com/refinvest-dev/integration/pull/94))를 연결했다. E2E는 로컬 Windows 격리 fixture의 12개 시나리오 통과이며 범위는 [증적](https://github.com/refinvest-dev/integration/blob/96720829e100274d6db1ba0e48d3e50168b700d6/evidence/import-session-deletion-main/2026-12-20-service-e2e.json)을 따른다. | Member 잠금 함수의 운영 설치, 커밋 응답 유실·409·504·동시 실행·Worker 중단/재시작의 서비스 수준 확인, Worker의 규모·운영 검증, Go migration·Core index의 운영 적용, 단일 쓰기 주체 전환 |
| Scope Guard/queue | Book 생성/replay와 Import 접수의 Account→Book 잠금·tombstone 공유 및 [Book 삭제와 Import의 두 커밋 순서](BOOK_DELETION_SCOPE_VERIFICATION.md) 검증. [Book 삭제 Workflow](../docs/design/workflow-deletion-storage/book-admission.md)에 [모듈별 Run inventory 및 정리 작업](BOOK_DELETION_SCOPE_VERIFICATION.md#모듈-저장소를-통한-run-inventory), [삭제 전용 위임·Member 재확인](BOOK_DELETION_SCOPE_VERIFICATION.md#삭제-전용-인증과-접수), [내부 HTTP와 같은 키 복구](BOOK_DELETION_SCOPE_VERIFICATION.md#내부-http-접수와-응답)를 연결. 격리 SQL로 [Run 식별자 등록과 삭제의 양방향 경합](BOOK_DELETION_SCOPE_VERIFICATION.md#run-식별자-등록과-삭제의-커밋-순서)을 확인 | Run 본체·Dispatch 접수, 전체 writer 잠금, private/attempt/result coverage, 운영 migration |
| Book 삭제 Worker | [선점과 checkpoint 재개](BOOK_DELETION_WORKER_LEASE.md), [취소 단계 전이](BOOK_DELETION_CANCELLATION.md), [Normalization 계획](BOOK_DELETION_RUNTIME_PLAN.md), [Run별 결과 저장](BOOK_DELETION_NORMALIZATION_RECEIPT.md), [backoff와 기한 초과](BOOK_DELETION_EXECUTION_FAILURE.md), [Run 작업공간 부재](BOOK_DELETION_RUN_COPY_VERIFICATION.md)를 기존 PostgreSQL에 격리 연결했다. [Go 업로드 후보](../docs/design/importing-storage/artifacts-publication-and-ack.md#프로세스-중단-뒤-후보-재조정)는 삭제 후 접수를 차단하고 기존 미채택 후보를 TTL 전에 정리할 수 있다. [Session 업로드 사본](BOOK_DELETION_SESSION_COPY_VERIFICATION.md)은 Core workspace와 Go 미결 파일을 확인한 뒤 해당 행의 부재를 기록한다. [Raw 슬롯·Artifact 사본](BOOK_DELETION_ARTIFACT_COPY_VERIFICATION.md)은 채택된 원본을 보존하고 정리된 행에 부재를 기록한다. [Revision·Core spool](BOOK_DELETION_REVISION_SPOOL_VERIFICATION.md)은 캡처된 Revision과 인계받은 temp root의 부재를 항목별로 기록한다. [TEMPORARY_COPIES](BOOK_DELETION_TEMPORARY_COPIES_CHECKPOINT.md)는 고정 작업 집합과 부재 증거를 검증해 같은 lease 아래 기록한다. [COMPUTE_RUNTIME](BOOK_DELETION_COMPUTE_RUNTIME_CHECKPOINT.md)은 정규화 부재 증거와 원 작업 집합을 대조하며 Analysis·재처리 범위가 있으면 보류한다. [PURGING_PRIMARY 진입](BOOK_DELETION_PRIMARY_PURGE_ENTRY.md)은 두 체크포인트와 현재 lease를 검증하고 phase를 갱신한다. [PRIMARY_DATA](BOOK_DELETION_PRIMARY_DATA.md)는 Record의 Book 하위 DB 행을 정리하고 부재·lease 반환을 한 Tx에 기록한다. [DERIVED_RESULTS·PURGING_OBJECTS 진입](BOOK_DELETION_OBJECT_PURGE_ENTRY.md)은 원 tombstone 아래 Record 파생 결과 증거를 확인하고 같은 Tx에서 전이한다. [RAW_OBJECTS·RAW_KEYS](BOOK_DELETION_RAW_STORAGE.md)는 Core·Go 로컬 원본과 live DEK·grant 부재를 확인한다. [COMPLETED](BOOK_DELETION_COMPLETION.md)는 원 lease 아래 여섯 체크포인트와 Record·Analysis의 부재 근거를 대조해 완료 시각·backup 예정일을 저장한다. [Book 삭제 Worker 모드](BOOK_DELETION_WORKER_RUNTIME.md)는 기존 요청을 자동으로 선점해 완료하고 재시작 뒤 이어서 처리한다. [Compute E2E](https://github.com/refinvest-dev/integration/pull/83)와 [Core 중계·기존 상태 GET](https://github.com/refinvest-dev/core-api/pull/191)은 별도 검증했다 | 운영 spool 인계·Analysis·재처리 사본 증거, Analysis·잔여 Storage 부재, 외부 Object·키 저장소 지원, 과거 NULL locator 근거 인계, 대형 Book purge 비용, 중첩 삭제 control, 이후 정리 단계의 실패 저장, 운영 Worker 배포·단일 writer 인계 |
| Normalization 원본 읽기 grant | [S1 격리 구현](NORMALIZATION_READ_GRANT_VERIFICATION.md): 원본 복호화 읽기, 단일 사용 grant 발급·소비, redemption handler와 조립 | 실제 key, 크기·동시성 측정, 운영 수용 |
| Normalization dispatch 제출 | [S2 격리 구현](NORMALIZATION_DISPATCH_VERIFICATION.md): 선점·전환 잠금, Compute 생성 요청, 결과별 저장, UNKNOWN 보류·재전송 복구. 제출할 수 없는 결과 쌍의 dispatch는 선점하지 않고 남긴다(V2 1단계) | 실제 Compute의 실패·UNKNOWN 경로, 보류 해제 절차 검증, 운영 활성화 |
| Normalization poll·grant 갱신 | [S3 격리 구현](NORMALIZATION_POLL_VERIFICATION.md): job 조회, attempt 전진과 grant 갱신, job 재시도 lineage, 원본 거절·운영 실패 저장 | 실제 Compute의 grant 갱신·job 재시도·실패, 운영 활성화 |
| Normalization 결과 수신·검증 | [S4 격리 구현](NORMALIZATION_RESULT_VERIFICATION.md): descriptor·payload 수신, 암호문 spool, lease를 확인하는 staging, 저장 행의 독립 재검증, [lease 안에 끝나지 않는 결과의 재시도 예산 기록](NORMALIZATION_RESULT_VERIFICATION.md#후속-lease-안에-끝나지-않는-결과) | V2 결과([설계안](../docs/design/normalization-worker/result-v2-supplement.md)의 제출 선점·Domain 계산·수신 staging과 행 대조, 발행의 보충 입력 저장, Worker의 V2 선점, 접수의 결과 쌍 설정까지 반영, 두 Session·삭제의 [격리 검증](NORMALIZATION_PUBLICATION_VERIFICATION.md#후속-결과-v2의-두-session과-삭제), 실제 Compute의 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/4df8754b2a55bbe163b111200f0caa4494f92c98/docs/normalization-worker-main-e2e.md#결과-v2와-v1-회귀), 배포 값은 V1), [보충 행 항목 한도 8 MiB](NORMALIZATION_RESULT_SIZE_VERIFICATION.md#보충-행-한도-8-mib), [크기 측정](NORMALIZATION_RESULT_SIZE_VERIFICATION.md)의 참조 검사 일곱 개 교체 뒤에도 남은 [issue 참조 검사](NORMALIZATION_RESULT_SIZE_VERIFICATION.md#남은-검사)의 제곱 시간, 동시성·heap·disk 측정, 운영 활성화 |
| Normalization Ledger 발행·ACK | [S5 격리 구현](NORMALIZATION_PUBLICATION_VERIFICATION.md): Revision 원자 발행, 삭제된 scope의 결과 폐기, ACK outbox 전달 | 큰 결과의 발행 시간 측정, 삭제와의 동시 실행, 운영 활성화 |
| Normalization Worker 모드 | [S6 격리 구현](NORMALIZATION_WORKER_VERIFICATION.md): 기본 off인 `normalization` 모드, 정리 tick, API의 선택적 grant 경로, API·Worker Main 통합 test. [서비스 E2E](https://github.com/refinvest-dev/integration/pull/93)(실제 Compute, 로컬 Windows, 합성 pin catalog) 통과 | 서비스의 drain·재시작·실패 경로, 모든 Core instance의 정규화 scheduler 끄기(core-api#206의 설정)와 나머지 전환 조건, 측정·관측 |
| receipt SQL | [test-only 실험](RECEIPT_STORAGE_SQL_SPIKE.md)의 실제 namespace/FK/원자 전환/ABA·control·bounded read 검증 | 실제 Store/보안/업무 의미·전체 writer·UNKNOWN/180일·streaming/운영 수용 |
| Member authority / 위임 | [Kotlin issuer vector](KOTLIN_DELEGATION_INTEROP.md)·[Core primary/MVC/PG](MEMBER_AUTHORITY_CORE_REVIEW.md)와 실제 Core→Go→Core HTTP/TLS/DB fixture 수용 | Core opt-in Bean·일반 Main/fleet 한정 수용 완료. 회원/DDL 인계·실제 key/secret/제어 운영은 별도 |
| 인증된 두 metadata 조회 | [명시 capability/검증](OWNER_QUERY_ADMISSION_VERIFICATION.md): jwt/v5·strict profile·service caller→Core HTTPS authority→현재 DB Guard 조립 | [Main/서비스 E2E](OWNER_QUERY_RUNTIME_VERIFICATION.md): 명시 TLS·Core 실제 컴포넌트/11개 fixture 수용. 기본 비활성화·key/회원·DB/단일 writer 인계·부하/운영 수용은 별도 |
| Aggregate ID | durable Snowflake allocator·격리 PostgreSQL 동시/재생성 검증 | node registry·legacy seed·schema 인계·실제 쓰기 소비자 연결 |
| 오류·version·시간/NULL | 23~26번 내부 규약 정리 | 실제 consumer별 mapping/CAS/precision/관측 검증 |
| .env | process env→실행 디렉터리 .env→기본값, 제한된 구문·64 KiB·민감값 없는 오류 | 실제 private 값·배포 secret 공급은 환경별 설정 |
| migration | 기존 source/catalog/history 조사 | 실제 인계 DB 검토·authority·baseline, 현재 적용 보류 |
| 계약/문서 전파 | context sibling을 읽는 방식 | Go snapshot/golden vector 자동화·revision/evidence 전파 |
| 테스트 | 기존 CI의 build/vet/필수 PostgreSQL/race와 실제 fixture | 전체 생산 경로/E2E·문서 snippet drift 자동화 |

## 현재 코드와 증거

- [Book 삭제 E2E](https://github.com/refinvest-dev/integration/pull/84)는 Analysis·재처리 Run이 없는 Book의
  로컬 삭제를 실제 Core·Go API·Worker·Compute에서 연결했다. [Account 삭제](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)는
  ADR-096 적용 설계와 [Book의 원 Account 관계 저장 및 Worker 재개 검증](BOOK_DELETION_PARENT_VERIFICATION.md)을 완료했다.
  [공유 Account 제어 행과 잠금 경합](ACCOUNT_DELETION_CONTROL_VERIFICATION.md)을 현재 Go 쓰기·Book 삭제에 연결했다.
  [Account 삭제 내부 접수](ACCOUNT_DELETION_ADMISSION_VERIFICATION.md)에서 차단·count·모듈 inventory·독립 Book 의존성을 저장한다.
  [Account Worker 선점과 실행 계획](ACCOUNT_DELETION_WORKER_PLANNING.md)을 내부 경로에 연결했다.
  [독립 Book 완료 증거 검증](ACCOUNT_DELETION_BOOK_DEPENDENCY_VERIFICATION.md)에서 원 receipt에 검증 기록을 결속한다.
  [내부 Book의 Normalization 정리](ACCOUNT_DELETION_INTERNAL_NORMALIZATION_VERIFICATION.md)는
  원 Account lease로 Compute에 요청하고 Run 단위 부재를 저장한다.
  [Account 임시 사본 정리](ACCOUNT_DELETION_TEMPORARY_COPIES_VERIFICATION.md)에서 내부 Book의 임시 파일과
  공유 spool을 확인하고 Account `TEMPORARY_COPIES`를 기록한다.
  [Account Compute 부재 집계](ACCOUNT_DELETION_COMPUTE_RUNTIME_VERIFICATION.md)는 원 작업과 per-Run 증거를
  대조하고 `COMPUTE_RUNTIME`을 기록한다. [Account primary purge 진입](ACCOUNT_DELETION_PRIMARY_PURGE_ENTRY.md)은
  두 체크포인트와 현재 근거를 다시 검증해 `PURGING_PRIMARY`로 전이한다.
  [내부 Book의 DB 정리](ACCOUNT_DELETION_INTERNAL_BOOK_PRIMARY_DATA.md)는 Book과 하위 Record를 제거하고 Book별
  DB 부재를 기록한다. [내부 Book의 원본·키 접근 부재](ACCOUNT_DELETION_INTERNAL_RAW_STORAGE.md)는 Account scope의
  `RAW_OBJECTS`·`RAW_KEYS`로 확정한다. [내부 Book 파생 결과 부재](ACCOUNT_DELETION_DERIVED_RESULTS.md)는 원 Record 작업 증거와
  Analysis의 빈 scope를 확인해 `DERIVED_RESULTS`를 기록한다. [Account PRIMARY_DATA 확정](ACCOUNT_DELETION_PRIMARY_DATA.md)은
  내부 Book과 원 독립 Book의 근거를 다시 확인하고 Account 행 제거와 체크포인트를 함께 커밋한다.
  [Account 완료](ACCOUNT_DELETION_COMPLETION.md)는 원 요청에서 `PURGING_OBJECTS`로 진입하고,
  실제 행 부재와 Record·Analysis의 전체 체크리스트를 다시 검증해 `COMPLETED`와 lease 반환을 함께 저장한다.
  [Account 삭제 Worker](ACCOUNT_DELETION_WORKER_RUNTIME.md)는 명시 모드에서 기존 요청을 자동 처리하며,
  중단 뒤 원 lease와 체크포인트로 재개한다. [Account DELETE 전용 권위와 HTTP](ACCOUNT_DELETION_HTTP_VERIFICATION.md)는
  내부 wire 후보를 격리 HTTP와 기본 비활성 API Main에 연결했다. Core는 [전용 위임·권위](https://github.com/refinvest-dev/core-api/pull/195)와
  [공개 Account DELETE의 Go 중계](https://github.com/refinvest-dev/core-api/pull/196)를 병합했다. 중계는 기본 비활성이며 선택 전에 Core 삭제 Worker 중단을 요구한다.
  [공개 DELETE부터 Go Worker 완료까지의 서비스 E2E](https://github.com/refinvest-dev/integration/pull/87)와 [Account·Book 삭제 전환 리허설](https://github.com/refinvest-dev/integration/pull/88),
  [인계 차단 사유 점검](https://github.com/refinvest-dev/integration/pull/89)도 병합됐다. 운영 데이터 인계·Core Worker 종료·백업 물리 만료는 후속이다.

- [CreateBook 검증](BOOK_CREATION_VERIFICATION.md), [Book 조립](../internal/modules/tradingrecord/book/create.go)

- [CreateAccount 검증](ACCOUNT_CREATION_VERIFICATION.md), [Account 조립](../internal/modules/tradingrecord/account/create.go)
- [runtime](../internal/bootstrap/runtime.go), [config](../internal/platform/config/config.go)
- [Runner](../internal/platform/database/runner.go), [module](../internal/modules/tradingrecord/module.go),
  [ownerquery bridge](../internal/bootstrap/ownerqueries.go)
- [Account 단건](../internal/modules/tradingrecord/ownerread/internal/application/account/get.go)·[Book 단건](../internal/modules/tradingrecord/ownerread/internal/application/book/get.go),
  [PostgreSQL reader](../internal/modules/tradingrecord/ownerread/internal/adapter/postgres/reader.go)
- [runtime 검증](RUNTIME_FOUNDATION_VERIFICATION.md), [조회 검증](ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md),
  [DB 인계 조사](OWNER_QUERY_HANDOVER_REVIEW.md)
- [authority/TLS](MEMBER_AUTHORITY_SPIKE.md), [서명 실험](DELEGATION_SIGNATURE_SPIKE.md),
  [Core 후속 계획](CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)

로컬 Windows socket/loader 실패와 Linux CI 성공을 구분한다. 새 문서의 error 예제 컴파일은 생산 오류
처리·HTTP mapping·실제 DB/서비스 E2E를 검증한 것이 아니다. 이전 Domain 예제 9개 검사는 해당 당시
로컬 검증이며 CI에 새 자동화가 추가됐다는 뜻이 아니다.

## 별도 확정/적용 gate

| 항목 | 현재 기본 방향 | 추가 확정/구현 위치 |
|---|---|---|
| 두 GET auth/위임·Member authority | ADR-086 채택, Go 명시 TLS Main·Core proxy·실제 컴포넌트 fixture 11개 수용 | Core 일반 Main/fleet 수용은 후속 증적 참조. 실제 신뢰 공급·운영 key/철회·회원 초기화·DB 인계/부하 수용. 다른 operation은 별도 profile |
| 공개 오류 상세 | 기존 ErrorResponse 유지, 내부 분류와 구분 | 새 code/status/message/retryable 필요 시 context 먼저 |
| client expectedVersion | 서버 내부 CAS와 별개로 stale 편집 방지 | 기존 응답에 필드 없음; wire 제안/전파 후 구현 |
| idempotency | 기존 namespace 유지. 재처리 원칙/receipt 정책은 ADR-080/081 채택 | profile/legacy·실제 durable admission/cleanup·UNKNOWN 복구. 다른 명령의 수명은 해당 계약 확인 |
| 목록 | 기존 page/size/total, 안정된 보조 정렬 | 신규 sort/cursor·고정 Revision 조회 계약 |
| 값/시간 | UTC metadata·필드별 precision/null·원본/hash 보존 | 실제 column·정본 비교, 기존 데이터를 일괄 정규화하지 않음 |
| ID | Snowflake 정책 유지, 기존 UUID 값/참조 보존 | node 배타/재기동·DB/wire/hash/lineage 인계 |
| DB 적용 | 같은 물리 DB·Go 소유 TradingReview만 인계 | 실제 history/FK/복구 검증 전 baseline/repair/replay 금지 |
| 실행 인계 | Core 기존 TradingReview 업무/Worker 중단 전제 | 초기 Core 경유 시 인증·중계 역할과 기존 업무 비활성 증거 |
| budget/ACK/URL 철회 | 기존 계약 우선, DRAFT 수치 비활성 | 실측·context lifecycle/ACK 채택·환경별 검증 |

서버 코드·DDL·secret/remote 설정 변경은 이 문서의 규약 정리와 별도다. 문서상 미해결 항목을 실제
사용자 DB reset, 임의 신규 UUID 변환, 인증 우회, prototype endpoint 활성화로 해결하지 않는다.

## 구현·이관 준비도 재검토

2026-11-08의 [준비도 검토](MIGRATION_READINESS_REVIEW.md)에서 Go build/vet·선별 단위 검증과
읽기 전용 integration catalog를 재확인했다. 격리된 업무 구현은 착수 가능하지만 계약 전파 실패,
공개 인증/연결·실제 DB 인계 gate는 남아 있다. 해당 보고서의 조사 SHA와 미실행 범위를 함께 읽는다. 당시 격리 구현 착수 가능 평가는 현재 설계 단계의 명시적인 구현 전환을 대체하지 않는다.

## .env 로딩 구현 이후

[설정 로딩 검증](DOTENV_LOADING_VERIFICATION.md)의 optional 파일·우선순위·오류/크기·전역 환경 비변경과 당시 binary 종료 사례를 따른다.
현재 Snowflake/Account·Book 기반의 구현 여부는 위 표를 확인한다. 설정 로딩 성공은 공개 인증/업무 쓰기·DB 인계를 완료한 증거가 아니다.

## Account/Book 모델·ID 기반 이후

[27번 모델](../docs/architecture/27-account-book-models.md)·[ADR-0002](../docs/adr/0002-durable-snowflake-allocation.md)·[검증 기록](ACCOUNT_BOOK_MODEL_VERIFICATION.md)을 따른다.
CreateAccount의 격리 Store/현재 Guard·멱등 접수 검증은 [새 기록](ACCOUNT_CREATION_VERIFICATION.md)을 따른다. 나머지 쓰기·실제 authority/HTTP·legacy seed/metadata migration·운영 node 배정은 남아 있으며 공개 생성/기존 DB 인계 완료로 표시하지 않는다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 지도](../docs/design/workflow-receipt-storage/README.md)와 [현재 준비도](DESIGN_READINESS.md)를 따른다. 정책 확정과 실제 cleanup/부재/복원 수용은 별개다.

## Receipt 필드·근거·key 보호 후속

[receipt 저장 지도](../docs/design/workflow-receipt-storage/README.md)의 필드/witness/key/codec 자료를 선택한다. 새 보안/업무 구현 완료를 뜻하지 않는다.

## Receipt 물리 관계·SQL 우선안

[물리 후보/SQL 자료](../docs/design/workflow-receipt-storage/README.md)와 [기술 검증 조건](DESIGN_READINESS.md)을 따른다. [격리 SQL 실행 기록](RECEIPT_STORAGE_SQL_SPIKE.md)은 선택한 synthetic 성질을 검증했다. 실제 업무/운영 DDL 수용은 별도다.

## ADR-082 source 리뷰·기술 검증 범위

[ADR-082 적용 지도](../docs/design/workflow-request-profile.md)를 따른다. 신규 입력 원칙·상한·encoding/오류 정책은 채택됐으며 과거 미채택 기록으로 재승인하지 않는다.
[wire/consumer 적용 지도](../docs/design/workflow-request-wire-contract.md)의 endpoint 고정 profile·오류/원문 중계·Request* 설계는 확정됐다. [격리 SQL 실험](RECEIPT_STORAGE_SQL_SPIKE.md)은 명시한 기술 범위로 수행했다. 실제 consumer/HTTP·메모리/업무 수용·나머지 물리/운영 조건과 구분한다.

## ADR-082 요청 예산·경계 검토

[요청 예산 검토](../docs/design/workflow-request-budget-review.md)를 따른다. 문자/byte/개수/depth 측정은 실제 HTTP/메모리·업무 수용이 아니다.
