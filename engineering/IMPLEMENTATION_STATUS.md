# Trading Review Go 현재 구현 상태

> **2026-11-15 정책 채택:** [ADR-080 연결](../docs/design/workflow-policy-decisions.md)·[기록](WORKFLOW_POLICY_ADOPTION_REVIEW.md)이 ①~④ 원칙의 현재 상태다.
> 아래 과거 미채택 기록은 당시 증적이며 새 채택을 취소하지 않는다. exact API/오류·receipt 수명/삭제·멱등성/profile/legacy는 관련 구현 전 문서 설계에서 확정한다.
> 구체 물리 model/SQL·Port/함수는 의미·Tx/오류 경계 안에서 상세 설계·구현 검증으로 구체화한다. 업무 구현/활성화·운영 인계는 별도다.


상태: **현재 구현의 진입점**. 이 문서는 제품 정본이나 검증 보고서를 대체하지 않는다.
코드 변경 시 이 표와 해당 증적을 함께 갱신한다. 원격 merge/배포 여부는 PR·배포 기록으로 별도 확인한다.

## 현재 진행: 설계 재검토

새 Store/멱등 creation/API 구현을 멈추고 [Domain·Use Case·API 설계안](PRE_IMPLEMENTATION_DESIGN_REVIEW.md)을
먼저 검토한다. 아래 표는 기존 구현 사실이며 설계 확정/후속 코드 작성 승인이 아니다.
기존 코드도 수정 후보와 대조하며 제품/DTO 변경은 context에서 먼저 확정한다.
[Account/Book 상세 Domain 카드](../docs/design/account-book-domain.md)는 검토안 작성 단계까지 진행했으며
parent 시각 조건·오류 결합·archive·값 호환성의 수정 후보와 남은 결정을 기록한다.
[8개 Use Case 명세](../docs/design/account-book-usecases/README.md)는 검토안 작성까지 진행했다.
실제 C/Q·Result·Store/HTTP 구현은 추가하지 않았다.
[API 매핑](../docs/design/account-book-api-mapping.md)과 context DRAFT에 필드/중계 검토안을 작성했다.
API/인증 profile·공개 필드/오류 채택과 snapshot 전파는 별도다.
[저장/Tx·인계 설계](../docs/design/account-book-storage/README.md)를 작성했으며 정책/잠금/값/ID·환경 gate는
남아 있다. [잔여 결정 리뷰](../docs/design/account-book-decisions.md)에 구체 우선안·대안과 상태를 기록했다.
[9개 operation contract draft](../docs/design/account-book-contract-draft.md)에 Context ADR-075·OpenAPI/정적 checker와
기존 public polling 연결을 구체화했다. runtime은 미연결이며 schema 검증과 semantic 실행 계획을 구분한다.
다음은 후보 계약·예제의 정책/consumer·auth/저장 gate 리뷰이며 새 업무 구현 전환이 아니다.

## Account/Book 검토의 현재 판정

| 구분 | 확인한 상태 | 다음 조건 |
|---|---|---|
| 설계 산출물 | Domain·8개 Use Case·API 매핑·저장/Tx·P01~P04/T01~T05/E01~E02 리뷰 작성 | 제품/wire 초안과 기술 우선안의 채택은 별도 기록 |
| 실행한 증거 | 기존 기술 기반/순수 테스트·정적 schema/예제·로컬 ID/값 비교·두 DB read-only 조사 | 실행 범위를 넘어 새 Guard/Store/HTTP·운영 인계를 검증했다고 하지 않음 |
| 계약 전파 | 현재 후보와 main 상태는 [인계 기록](ENVIRONMENT_HANDOVER_REVIEW.md)의 SHA별 결과로 확인 | clean artifact/collector·Core snapshot merge와 main 동기화를 구분 |
| 미실행 계획 | 각 리뷰의 새 제품·기술 수용 계획은 미실행 | 실제 소비자/SQL/인증·삭제/복구·E2E 검증 필요 |
| DB 경로 | 로컬 Core 후보 TR 부재·integration fixture 상태 관측, 확정 target 미지정 | 기존 공유 DB의 TR 신규 설치 / 별도 legacy upgrade / integration 리허설을 구분 |
| Import Domain 설계 | [Session/Artifact/Run 카드](../docs/design/importing-domain/README.md)·source 대조 작성 | [9개 Use Case/API](../docs/design/importing-usecases/README.md) 및 [저장/Tx](../docs/design/importing-storage/README.md)·[Worker](../docs/design/normalization-worker/README.md)·[Port/SQL](../docs/design/importing-persistence/README.md) 작성·통합 수용/물리 검증 후속, 코드 구현 전환 아님 |

DB 대상·authority 확인은 운영 적용의 조건이다. 독립적인 Domain 설계나 계약 리뷰까지 막는 조건은 아니다.
대상 지정만으로 업무 구현을 시작하지 않으며, 명시한 구현 범위의 전환과 제품/기술 수용 기준을 함께 확인한다.

## main 계약·smoke 복구 확인

Core #122와 integration #57이 반영된 main 조합에서 기본 Contract sync/API smoke와 새 전파·collector의
success/current 및 다섯 checkout의 clean 상태를 확인했다. [최신 복구 기록](ENVIRONMENT_HANDOVER_REVIEW.md#main-ci-복구-완료)을 읽는다.
과거 실패/후보 검증 기록을 현재 main 실패로 해석하지 않는다. Go 업무 E2E·실제 DB 인계/정책 채택은 여전히 별도다.
Import Domain과 [9개 Use Case/API 매핑](../docs/design/importing-usecases/README.md)을 작성했다.
12개 리뷰 항목·새 24개 미실행 수용 계획을 정리했다. [Context 계약 후보 연결](../docs/design/importing-contract-review.md)에
ADR-076 미채택 권장안·consumer/새 제품 계획 24개와 적용 gate를 연결했다.
[내부 HTTP 후보](../docs/design/importing-http-contract-draft.md)에 9개 operation·정적 116개 예제/39개 사례·20개 변이와
24개 미실행 semantic 계획·authority/profile/쓰기 선행 gate를 연결했다.
[저장/Tx 상세 검토](../docs/design/importing-storage/README.md)에 소비자 능력·일반 Update/Admission/Publication·
잠금/시각/UNKNOWN·Object/Stage/ACK·ID/legacy 인계와 source 차이 10건·새 24개 미실행 수용 계획을 작성했다.
[Import 전파 최신 기록](IMPORT_CONTRACT_PROPAGATION_REVIEW.md)에서 snapshot/분류 반영과 이전 Context/main·최신 candidate
검증의 실제 SHA를 구분한다. 후속 관측에서 Core #128·Go #39가 merge됐고 최신 main SHA 고정 sync/smoke·clean artifact와
Core main CI를 확인했다. 이전 미병합 표기는 이력이며 현재 snapshot 선행 조건은 해소됐다.
[Worker 실행 명세](../docs/design/normalization-worker/README.md)에 W01~W10·source 리뷰 10건·새 28개 미실행 계획을 작성했다.
[저장 Port/SQL 계약안](../docs/design/importing-persistence/README.md)에 P01~P14 메서드·receipt/실패·CAS/counter/clock·
정확 Query pointer·request fence/parent 잠금·stage sealing/삭제 scope proof·source 제약/index를 작성했다.
8개 리뷰 항목·새 16개 수용 계획은 미실행이며 실제 SQL/EXPLAIN·경합/운영 인계 증거가 아니다.
[Import 통합 판정](../docs/design/importing-decisions.md)·[리뷰 기록](IMPORT_INTEGRATED_DESIGN_REVIEW.md)에
IT-T01~T08·IC/환경 조건과 IIR-R01~R07을 정리했다. Account/Book·Import의 공통 request fence→carrier→parent·
Guard 뒤 semantic claim·safe wrapping 경계를 정합화했고 기존 계획을 재사용했다. SQL/경합·정책 채택은 별도다.
[Ledger Domain/모듈 계약](../docs/design/ledger-domain/README.md)에 Revision/VO·New/Restore/불변 발행·membership/근거·
Manifest/ReviewUnit/Allocation·V2 supplement·Query/Analysis/Workflow 경계를 작성했다. source 리뷰 10건·새 16개 계획은 미실행이다.
신규/legacy ID 저장·createdAt anchor/lineage·정확 public/evidence projection 등 source 차이는 별도 검토다.
[Ledger Use Case/API 매핑](../docs/design/ledger-usecases/README.md)에 LUC-01~08·C/Q/Result·public req/res·
read/control/발행 경계와 source 차이 10건·새 20개 미실행 계획을 작성했다.
LP01~05는 createdAt/ID/lineage/완전 응답·정렬/evidence page의 미채택 권장안이다.
[Context ADR-077 연결](../docs/design/ledger-contract-review.md)에 의미/대안·consumer·LR-G01~08·새 14개 미실행 계획·전파/복구를 구체화했다.
현재 schema/ID migration·새 Ledger ingress 채택은 아니다.
[Analysis Domain 카드](../docs/design/analysis-domain/README.md)에 bounded Run·Config/source/input pin·불변 결과/Metric/Finding·
internal/public role·selection/Record batch·Lifecycle/복합 공개와 Go 모델링을 작성했다.
source 차이 12건을 기록했고 새 18개 수용 계획은 미실행이며 public 취소·logical/source key·Metric/근거 매핑을 후속 계약 조건으로 분리했다.
[Analysis Use Case/API 카드](../docs/design/analysis-usecases/README.md)에 public 8개·내부 일반/복합 발행 2개를 작성했다.
V2 proof 뒤 짧은 PENDING/Dispatch 접수·Worker 입력 준비/once-only binding으로 Domain 우선안을 보완했다.
source 차이 12건·AP01~06 후보와 새 22개 미실행 계획을 연결했다.
[Context ADR-078 연결](../docs/design/analysis-contract-review.md)에 같은 후보의 의미/대안·consumer/legacy·AR-G01~08·새 16개 미실행 계획과 전파/복구를 정리했다.
후보는 미채택이다. [Analysis HTTP 연결](../docs/design/analysis-http-contract-draft.md)에 versioned read 9개·내부 10개와
req/res·인증·오류/수명·원정본 projection을 구체화했다. 199 예제·60 위험 변이는 정적 검사이며 16개 제품 계획은 미실행이다.
[Analysis 저장/Tx](../docs/design/analysis-storage/README.md)에 작은 소비자 Reader/Store·접수/두 입력 BindOnce·
잠금/UNKNOWN·stage/일반·복합 공개/ACK·조회 snapshot/근거와 source 리뷰 10건을 작성했다.
새 AST-A01~24는 미실행이다. [Analysis Worker](../docs/design/analysis-worker/README.md)에 AW01~11·
create/grant UNKNOWN·최초 receipt/현재 status·독립 budget·수신/ACK·Analytics absence/종료와 source 10건을 작성했다.
새 AWR-A01~28은 미실행이다. [Analysis Port/SQL](../docs/design/analysis-persistence/README.md)에 APC-P01~15·
입출력/오류·request/논리 fence·epoch/row version·stage/원자 공개/ACK/control·FK/index와 source 8건을 작성했다.
새 APC-A01~16·실제 SQL/EXPLAIN/DB 수용은 미실행이다. [Analysis 통합 판정](../docs/design/analysis-decisions.md)·
[리뷰 기록](ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)에 AT-T01~09·불일치/생략 수정·기존 계획 연결과 제품/증적 gate를 정리했다.
[Workflow 상세 설계](../docs/design/workflow/README.md)에 모듈 소유 Domain·삭제/복합 재처리·WUC-01~12의
C/Q/Result·참여 capability/Tx owner·현재 public 매핑을 작성했다. [리뷰](WORKFLOW_DOMAIN_USECASE_REVIEW.md)의
WFR-R01~12·기존 수용 계획·WF-G01~08은 source 대조/미실행 조건이며 Workflow runtime/SQL 구현 증거가 아니다.
다음은 Context 후보 연결·Workflow 저장/Tx·실행 단계/Port 상세 검토다. 업무 코드/DDL은 추가하지 않았다.
Core snapshot #129는 조사 시 open/CI 성공으로 최신 sync/E2E 완료는 별도다.
업무 구현/실제 DB 인계는 수행하지 않았다.

## 읽기와 상태 구분

1. context의 채택 ADR/제품·OpenAPI 정본을 확인한다. ADR-071/073/074/075의 DRAFT를 runtime 계약으로 쓰지 않는다.
2. Go의 [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md)과 [ARCHITECTURE](../ARCHITECTURE.md)를 읽는다.
3. 작업별 [21](../docs/architecture/21-coding-conventions.md)·[23](../docs/architecture/23-reader-store-contracts.md)·
   [24](../docs/architecture/24-error-contracts.md)·[25](../docs/architecture/25-time-values-null.md)·
   [26](../docs/architecture/26-test-reference-docs.md)의 작성 기준을 적용한다.

규약 채택은 구현 완료가 아니다. source는 구현 사실이고 규약과 다르면 drift를 기록한다. 과거 실험의 성공은
해당 보고서 범위에 한정한다. 이전 문서의 당시 "미구현" 설명은 해당 시점의 이력으로 읽고 현재 상태는 아래
source 링크와 표를 확인한다. code/정본 snapshot 자동 동기화가 이미 구축됐다고 가정하지 않는다.

## 구현·미구현

| 영역 | 현재 사실 | 남은 일/증적 |
|---|---|---|
| API/Worker runtime | cmd/bootstrap/config/logging·probe·drain/join 구현 | business HTTP/job·배포/부하 검증 |
| API endpoint | livez/readyz 기술 probe | 업무 요청 인증·DTO·owner query mount 미연결 |
| Worker | live 200/ready 503 standby | durable claim/dispatch/poll/publication/ACK job 연결 |
| DB Tx | production Runner/Scope와 기술 검증 | 실제 command 멱등 복구/전체 writer·운영 retry |
| Account/Book | ownerquery + New/Restore/Rename/Snapshot·private validate | Store/현재 Guard·멱등 creation·public wire |
| Reader 경로 | adapter/outbound/persistence/ownerquery | postgres 이름 이동은 별도 코드 검증 |
| Scope Guard/queue | 격리 DB 실험에서 일부 경합/lease 검증 | 전체 production SQL·잠금 순서·삭제 inventory |
| Member authority | synthetic 결정 + 실제 TLS transport 실험 | Core issuer/권위 DB/endpoint·실제 철회/운영 |
| JWT ingress | 격리 RSA/profile→TLS 실험 | production verifier/library 검토·인증 연결 |
| Aggregate ID | durable Snowflake allocator·격리 PostgreSQL 동시/재생성 검증 | node registry·legacy seed·schema 인계·실제 쓰기 소비자 연결 |
| 오류·version·시간/NULL | 23~26번 내부 규약 정리 | 실제 consumer별 mapping/CAS/precision/관측 검증 |
| .env | process env→실행 디렉터리 .env→기본값, 제한된 구문·64 KiB·민감값 없는 오류 | 실제 private 값·배포 secret 공급은 환경별 설정 |
| migration | 기존 source/catalog/history 조사 | 실제 인계 DB 검토·authority·baseline, 현재 적용 보류 |
| 계약/문서 전파 | context sibling을 읽는 방식 | Go snapshot/golden vector 자동화·revision/evidence 전파 |
| 테스트 | 기존 CI의 build/vet/필수 PostgreSQL/race와 실제 fixture | 전체 생산 경로/E2E·문서 snippet drift 자동화 |

## 현재 코드와 증거

- [runtime](../internal/bootstrap/runtime.go), [config](../internal/platform/config/config.go)
- [Runner](../internal/platform/database/runner.go), [module](../internal/modules/tradingrecord/module.go),
  [ownerquery bridge](../internal/bootstrap/ownerqueries.go)
- [ownerquery application](../internal/modules/tradingrecord/internal/application/ownerquery/service.go),
  [PostgreSQL reader](../internal/modules/tradingrecord/internal/adapter/outbound/persistence/ownerquery/reader.go)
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
| auth/위임·Member 상태·archive | ADR-074/보완안 DRAFT | context 채택 검토·Core/Go 구현·운영 key/철회 |
| 공개 오류 상세 | 기존 ErrorResponse 유지, 내부 분류와 구분 | 새 code/status/message/retryable 필요 시 context 먼저 |
| client expectedVersion | 서버 내부 CAS와 별개로 stale 편집 방지 | 기존 응답에 필드 없음; wire 제안/전파 후 구현 |
| idempotency | 기존 owner+operationId+key, target은 semantic fingerprint | retention/만료 복구·실제 durable admission, namespace 임의 변경 금지 |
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

[설정 로딩 검증](DOTENV_LOADING_VERIFICATION.md)에서 optional 파일·우선순위·오류/크기/개행·
전역 환경 비변경과 실제 API/Worker binary 8개 종료 사례를 확인했다. Snowflake·Account/Book 쓰기·
공개 인증·DB migration 인계는 다음 별도 구현이며 이번 설정 변경으로 gate가 닫히지 않는다.

## Account/Book 모델·ID 기반 이후

[27번 모델](../docs/architecture/27-account-book-models.md), [ADR-0002](../docs/adr/0002-durable-snowflake-allocation.md),
[검증 기록](ACCOUNT_BOOK_MODEL_VERIFICATION.md)을 확인한다. actual Store/Guard·멱등 접수와 기존 ID seed/
metadata migration·운영 node 배정은 남아 있다. 이 기반을 공개 생성/기존 DB 인계 완료로 표시하지 않는다.

[Workflow Context 후보 연결](../docs/design/workflow-contract-review.md)과
[리뷰 기록](WORKFLOW_CONTRACT_REVIEW.md)에 ADR-079/WP01~04·WUC 영향·WR-G01~08을 연결했다.
명시 outputs·동기 410/422+durable 실패·원 receipt replay/명시 retry·accepted Session 보존/child는 미채택이다.
WF-G01/02는 후보 작성까지 진행했고 나머지 정책/물리/수명/실제 부재·authority/운영 gate도 열려 있다.
[삭제 저장/Tx·checkpoint](../docs/design/workflow-deletion-storage/README.md)와
[리뷰 기록](WORKFLOW_DELETION_STORAGE_REVIEW.md)에 WUC-01~04·원자 접수/count/closure·실행 proof·control/remediation을 상세화했다.
source 12건·기존 계획 연결이며 실제 SQL/semantic 수용은 미실행이다.
[재처리 저장/Tx·실행 단계](../docs/design/workflow-reprocessing-storage/README.md)와
[리뷰 기록](WORKFLOW_REPROCESSING_STORAGE_REVIEW.md)에 WUC-05/08~12·원 실패 receipt·child/BindOnce·stable private source·
parent/child lease·최종 공개/실패/UNKNOWN/ACK 수명을 상세화했다. source 12건/기존 계획 연결이며 SQL/semantic 수용은 미실행이다.
[Workflow Port/SQL](../docs/design/workflow-persistence/README.md)에 WFP-P01~19·receipt/오류·조건부 SQL/제약/전체 writer와
source 10건을 작성했다. [통합 판정](../docs/design/workflow-decisions.md)·[리뷰 기록](WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md)에
WT-T01~08/WIR-R01~08·기존 계획/제품/증적 gate를 연결했다. SQL/semantic 수용은 미실행이다.
[Workflow HTTP/DTO 후보 연결](../docs/design/workflow-http-dto-review.md)·[리뷰 기록](WORKFLOW_HTTP_DTO_REVIEW.md)에
Context registry/field/receipt/authority 후보와 Go C/Q/Result·mapper 경계를 고정 연결했다.
후속 [Workflow OpenAPI 후보](../docs/design/workflow-openapi-review.md)·[기록](WORKFLOW_OPENAPI_REVIEW.md)은 Context 4+4 operation·정적 schema/예제/변이를
고정 연결한다. Go는 문서만 변경하며 새 업무 DTO/Use Case/HTTP/Worker·SQL을 구현하지 않는다.
후속 [consumer 통합 판정](../docs/design/workflow-consumer-review.md)·[기록](WORKFLOW_CONSUMER_REVIEW.md)은 선언/실제 source·legacy/원 receipt·
불명 pin·Web 중계/abort·child projection과 WR/WF 잔여 gate를 연결한다. 새 업무 코드/schema/hash/vector/SQL은 추가하지 않는다.
후속 [① identity/hash 논의](../docs/design/workflow-identity-policy-review.md)·[기록](WORKFLOW_IDENTITY_POLICY_REVIEW.md)은
검증 owner·신규 표현 후보와 legacy key/profile·중복 방지 조건을 연결한다. ① 미채택이며 ② binding·③ receipt·④ source pin은 뒤 논의다.
새 hash/vector/schema·업무 코드를 추가하지 않았다. 정적/문서 성공과 제품 채택/구현 전환은 별도다.


후속 [② binding 검토](../docs/design/workflow-binding-policy-review.md)·[기록](WORKFLOW_BINDING_POLICY_REVIEW.md)은
same-key request binding과 cross-key execution 동등성·reason/audit·retry parent 자격을 나누고 ① Config/legacy 권고 범위를 명확히 했다.
①/②는 미채택이며 새 hash/vector/schema·Store/Use Case/SQL/Worker/HTTP를 구현하지 않았다.
후속은 정확 채택 범위 확인과 ③ 원 admission receipt, 이후 ④ source pin 논의다. 문서/CI 성공을 의미 수용이나 정책 채택으로 보지 않는다.


후속 [③ receipt 검토](../docs/design/workflow-receipt-policy-review.md)·[기록](WORKFLOW_RECEIPT_POLICY_REVIEW.md)은
원 admission decision·현재 Run View/trace와 request별 수렴 audit·commit/응답 유실/UNKNOWN·TTL/삭제/legacy를 연결한다.
①~③은 미채택이며 새 receipt schema/hash/vector·Store/Use Case/SQL/HTTP/Worker 구현은 추가하지 않았다.
후속은 정확 채택 범위 확인과 ④ 불명 source pin 거절/기록 논의다. 기존 기술 CI와 새 업무 의미 수용을 구분한다.


후속 [④ source pin 검토](../docs/design/workflow-source-pin-policy-review.md)·[기록](WORKFLOW_SOURCE_PIN_POLICY_REVIEW.md)은
정상 legacy 부족·기술 오류·원 receipt UNKNOWN을 분리하고 지원 source 제한·versioned No-Run 거절을 미채택 후보로 연결한다.
현재422/Run·hash/schema를 바꾸거나 새 Store/SQL/HTTP/Worker·거절 응답·보관 예외를 구현하지 않았다.
①~④의 통합 채택/보류/수정 결정표와 variant/consumer·수명/삭제·실제 수용/전파 계획이 후속이다. 업무 구현은 별도다.


최신 [①~④ 통합 결정표](../docs/design/workflow-policy-decisions.md)·[기록](WORKFLOW_POLICY_DECISIONS_REVIEW.md)은
설계 채택 권고·조건부 보완·보류와 request intent/facts·No-Run variant/수명·FAILED 수렴의 연관 결정을 정리했다.
①~④는 미채택이며 schema/hash/vector·SQL·Store/Use Case/HTTP/Worker·migration을 새로 구현하지 않았다.
후속은 실제 결정 범위 기록과 필요한 계약/consumer·legacy·snapshot/sync·운영 수용 계획이며 업무 구현 전환은 별도다.


후속 [admission 상세 계약](../docs/design/workflow-admission-contract.md)·[기록](WORKFLOW_ADMISSION_CONTRACT_REVIEW.md)은
원 request/receipt·No-Run422 code/schema·분류/현재 Guard/Tx·consumer 조건을 구체화했다. Context DRAFT와 정적 검사는 업무 runtime 구현이 아니다.
수명 수치/보존 방식은 명시 선택 대기이며 새 Go Store/SQL/HTTP/Worker·TTL/cleanup은 구현하지 않았다. 채택된 ADR-080 원칙은 유지한다.


**2026-11-15 ADR-081 수명 확정**: [현재 정책 연결](../docs/design/workflow-admission-contract.md)·[기록](WORKFLOW_RECEIPT_RETENTION_REVIEW.md)이 과거 선택 대기보다 우선한다.
최소 원장 Book 수명·진단30일·삭제 후 최소 차단180일이며 명시 삭제·예약 공백 없는 전환·owner+operation key 차단을 따른다.
정책은 재승인하지 않는다. 새 SQL/TTL/cleanup·Store/HTTP/Worker를 구현한 것은 아니며 실제 저장/경합/삭제/복원 수용·운영 활성화는 별도다.

## ADR-081 후속 receipt 저장·Tx 설계

[receipt 저장 상세](../docs/design/workflow-receipt-storage/README.md)·[검토 기록](WORKFLOW_RECEIPT_STORAGE_REVIEW.md)에서
Record 소유 최소 원장/진단/차단·작은 Reader/Store 능력·key-first 예약 전환/해제·slot incarnation/claim/anchor CAS·bounded cleanup/restore를 읽는다.
채택된 Book 수명/P30D/control+P180D는 유지한다. 기존 namespace graph에 receipt mutation 참여를 보완했으며 parent 잠금 뒤 key를 추가하지 않는다.
기술 우선안/미실행 수용 계획이다. Context 정책/schema·업무 코드·SQL/DDL·cleanup·실제 경합/부재/복원·업무 구현 활성화를 추가한 것은 아니다.

## Receipt 필드·근거·key 보호 후속

[descriptor/decision](../docs/design/workflow-receipt-storage/descriptor-and-decision.md)·[witness/진단](../docs/design/workflow-receipt-storage/witness-and-diagnostics.md)에서
full request/Target/Config 경로·presence·원 decision·필수 근거 동수명과30일 진단 allowlist를 확인한다.
[key/control](../docs/design/workflow-receipt-storage/key-and-control-protection.md)·[codec/legacy](../docs/design/workflow-receipt-storage/legacy-and-codec.md)·[기록](WORKFLOW_RECEIPT_FIELDS_REVIEW.md)은
최소 key 보호 표현/쓰기 차단 정비 회전·root 독립 control·nested extension/값 동등성·정확 상한/이관 gate를 구체화한다.
ADR-080/081의 namespace/보존 기간은 유지한다. 기술 권고/미실행 계획이며 Context/schema·crypto/SQL·업무 구현/활성화는 추가하지 않았다.

## Receipt 물리 관계·SQL 우선안

[계약 경계](../docs/design/workflow-receipt-storage/contract-boundaries.md)·[물리 모델](../docs/design/workflow-receipt-storage/physical-model.md)·[SQL/잠금](../docs/design/workflow-receipt-storage/sql-and-lock-plan.md)에서
Context ADR-082 미채택 후보와 여섯 relation·FK/unique/index·profile SHARE→namespace advisory fence→slot/Guard/control·CAS/해제를 읽는다.
[수용 계획](../docs/design/workflow-receipt-storage/physical-review-and-acceptance.md)·[기록](WORKFLOW_RECEIPT_PHYSICAL_REVIEW.md)은 실제 FK/권한/이력·전체 writer/복원 gate를 구분한다.
현재 API/hash·ADR-080/081은 유지한다. 후보 수치/closed nested/시각 비교 채택·SQL 실행/DDL·업무 코드/운영 활성화는 수행하지 않았다.

## ADR-082 source 리뷰·기술 검증 범위

[채택 범위 리뷰](../docs/design/workflow-request-profile-review.md)·[기록](WORKFLOW_REQUEST_PROFILE_REVIEW.md)을 먼저 읽는다.
Config hash/DTO의 실제 표기 변화 때문에 기존 동일 instant 자동 동등화 권고를 수정했다. canonical 입력 표기 수정·구조 원칙 권고·정확 수치 보류를 구분하며 ADR-082는 아직 미채택이다.
[격리 SQL 계획](../docs/design/workflow-receipt-storage/sql-verification-plan.md)은 향후 기술 실험 범위만 제안한다. 이번에는 source/fixture 기반 순수 함수·DTO 관측과 문서 작업만 수행했다.
새 SQL/DDL/업무 코드·정책 채택/운영 활성화는 없고 ADR-080/081·legacy hash/key·원 receipt를 유지한다.

## ADR-082 요청 예산·경계 검토

[예산 검토](../docs/design/workflow-request-budget-review.md)·[기록](WORKFLOW_REQUEST_BUDGET_REVIEW.md)을 읽는다.
200자/UTF8 bytes·map 개수·wire body/depth는 별도 조건이다. 기존 schema/synthetic JSON 측정은 실제 caller/HTTP/decoder 메모리·업무 수용이 아니다.
ADR-082 채택은 명시 결정 대기이며 정확 수치는 후보다. 새 업무/SQL·codec/runtime·운영 활성화 없이 ADR-080/081·legacy/hash/key를 유지한다.
