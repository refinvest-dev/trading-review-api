# 문서 소유권

`architecture/`는 Go 저장소 소유 구현 문서다. context 제품 정본의 복사본이 아니다.
현재 정본은 `../../../context`에서 직접 읽는다. 후속 snapshot은 `docs/context/`처럼 별도
namespace에 두고 동기화 manifest·revision을 함께 관리한다. 경로는 도구 parameter로 변경 가능해야 한다.
context의 `ARCHITECTURE.md`를 이 저장소의 루트 `ARCHITECTURE.md`에 덮어쓰지 않는다.

`GIT_WORKFLOW.md`는 이 저장소 소유의 Git 규칙이다. Core 규칙을 기준으로 채택했으며
context snapshot 동기화 대상에 포함하지 않는다.

## 현재 구현 진입점

[실행 기반](architecture/16-runtime-foundation.md)은 실제 cmd/config/logging/DB/probe/drain API와
설정·예제·남은 업무 gate를 설명한다. [검증 기록](../engineering/RUNTIME_FOUNDATION_VERIFICATION.md)은
실행한 검사와 실패·미검증을 구분한다.

[Account/Book 조회](architecture/17-account-book-owner-queries.md)는 실제 module.go/정책/Use Case/
adapter/Tx bridge의 첫 구현이다. [검증 기록](../engineering/ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md)과
[catalog profile](../engineering/account-book-schema-profile.json)을 함께 읽는다.


## 구현 전 Domain 설계

[ImportSession·Artifact·NormalizationRun 카드](design/importing-domain/README.md)는 소유권·상태·입력 pin·
raw/실행 수명과 Core/Compute source 차이·미실행 수용 계획을 정리한다. 현재 runtime 구현과 제품 정책 채택은 구분한다.

## Import Use Case·API 상세화

[9개 카드와 API 매핑](design/importing-usecases/README.md)은 C/Q/Result·stream 소유권·durable 접수와 현재 조회·
raw-only/Session 삭제·오류/멱등/Tx와 source 차이를 연결한다. 새 24개 계획은 미실행이며 내부 wire/저장·업무 구현은 후속이다.

[Import 계약 후보 연결](design/importing-contract-review.md)은 Context ADR-076의 미채택 정책/consumer·
identity/replay/응답/오류와 후속 internal wire·저장/실행 gate를 연결한다. 후보·CI와 정책 채택/업무 구현을 구분한다.

[Import 내부 HTTP 후보](design/importing-http-contract-draft.md)는 9개 operation·별도 audience/scope·DTO/오류와
정적 예제/거부·미실행 semantic 계획·authority 확장/쓰기/전파 gate를 연결한다. runtime API mount는 추가하지 않았다.

[Import 저장/Tx 검토](design/importing-storage/README.md)는 일반 Update와 Admission/Publication의 원자 계약·
Reader projection/command Load·lock/clock/UNKNOWN·Object/Stage/ACK·기존 ID/NULL/인계를 다섯 문서로 나눈다.
10개 source 리뷰와 새 24개 수용 계획은 미실행이다. [전파 기록](../engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md)은
이전 Context/main·최신 candidate와 snapshot 반영 후의 최신 main sync/smoke 증거를 구분한다.

[Normalization Worker 실행 명세](design/normalization-worker/README.md)는 10개 단계의 입력/짧은 Tx/외부 작업/CAS·
독립 counter/시계·UNKNOWN/grant update key 보존·수신/발행/ACK·삭제/drain을 다섯 문서로 상세화한다.
source 리뷰 10건·새 수용 계획 28건은 미실행이며 실제 Worker 업무 binding은 추가하지 않는다.

[Import 저장 Port/SQL 계약안](design/importing-persistence/README.md)은 P01~P14의 메서드/입출력·원자 단위와
일반 Update/Admission·claim/UNKNOWN/grant·Stage/Publication/ACK·counter/시계·전체 잠금/제약을 구체화한다.
22개 Core source target·8개 리뷰 항목·새 16개 미실행 계획을 연결하며 SQL은 검토용이고 DB에 실행하지 않았다.

[Import 통합 판정표](design/importing-decisions.md)는 Domain/Use Case/HTTP·저장/Worker/Port의 기술 우선안·
미채택 제품 후보·환경 증적 대기를 구분한다. [리뷰 기록](../engineering/IMPORT_INTEGRATED_DESIGN_REVIEW.md)에
공통 잠금·fence와 semantic claim·carrier·오류 경계의 정합화와 기존 미실행 계획 연결을 기록했다.
다음 설계 범위는 LedgerRevision/Manifest/Evidence·membership/ReviewUnit과 조회/발행 공개 계약이다.

[Ledger Domain·모듈 계약](design/ledger-domain/README.md)은 불변 Aggregate/VO·bounded 내용 참조·New/Restore/Stamp·
record membership/provenance·Manifest·ReviewUnit/Allocation·V2 보충 입력과 Query/Analysis/Workflow 경계를 다섯 문서로 나눈다.
source 리뷰 10건·새 LGR-A01~16은 미실행이며 신규 ID/기존 UUID·createdAt/lineage·공개 query/evidence mapping은 후속 수용 조건이다.

[Ledger Use Case/API 매핑](design/ledger-usecases/README.md)은 public Revision Query 2개·Analysis가 소비하는 Record 조회 4개·
일반/복합 내부 발행 2개를 C/Q/Result·권한/snapshot·원자성/오류/수명 카드로 구체화한다.
createdAt·mixed ID·lineage·완전 응답/정렬·evidence bundle의 LP01~05는 미채택이며 source 리뷰 10건·새 계획 20건은 미실행이다.

[Ledger Context 계약 리뷰 연결](design/ledger-contract-review.md)은 ADR-077 DRAFT·LP01~05 의미/대안·consumer/호환성·
LR-G01~08·14개 미실행 계획과 snapshot·단일 writer/복구 순서를 연결한다. 현재 API/DDL은 유지하며 다음은 Analysis Domain 상세 검토다.

[Analysis Domain·모듈 경계](design/analysis-domain/README.md)는 Run/Config·입력 pin·불변 결과/Metric/Finding·selection/근거·
Record/Workflow·Lifecycle와 Go 모델링을 구체화한다. source 차이 12건을 기록했고 새 AND-A01~18은 미실행이며 다음은 Analysis Use Case/API 카드다.

[Analysis Use Case/API 매핑](design/analysis-usecases/README.md)은 10개 카드·C/Q/Result·req/res·Guard/read/발행 Tx와
durable 접수 뒤 입력 준비/once-only binding을 구체화한다. AP01~06은 미채택 후보이며 새 AUC-A01~22는 미실행이다.

[Analysis Context 계약 리뷰 연결](design/analysis-contract-review.md)은 ADR-078 DRAFT·AP01~06의 의미/대안·consumer/legacy·
AR-G01~08·16개 미실행 계획과 snapshot/복구 순서를 연결한다. [Analysis HTTP 초안 연결](design/analysis-http-contract-draft.md)에 versioned read/내부 19개 operation·service/위임·typed projection/selection·
오류/수명과 정적 검증 한계를 작성했다.
[Analysis 저장/Tx 설계](design/analysis-storage/README.md)는 Reader/Store·접수/입력 채택·parent-first Tx/CAS/UNKNOWN·
sealed stage/발행/ACK·current Guard/snapshot·source 10건과 새 24개 미실행 계획을 여섯 문서로 구체화한다.
[Analysis Worker 실행 명세](design/analysis-worker/README.md)는 AW01~11·create 202/200·최초 grant receipt/현재 status·
유한 보관 창의 UNKNOWN·단계별 budget·result/ACK·실제 부재/종료와 source 10건/새 28개 미실행 계획을 구체화한다.
[Analysis 저장 Port/SQL](design/analysis-persistence/README.md)에 APC-P01~15·입출력/오류·request/논리 fence·
epoch/version·stage/발행/ACK/control·cross-module FK/private source·제약/index 후보를 다섯 문서로 작성했다.
source 대조 8건·새 APC-A01~16은 미실행이다. [Analysis 통합 판정](design/analysis-decisions.md)·
[리뷰 기록](../engineering/ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)에 AT-T01~09·계층별 요약 수정·기존 계획/제품/증적 gate를 연결했다.
후속 [Workflow Domain/Use Case](design/workflow/README.md)·[Context 후보 연결](design/workflow-contract-review.md)에
WUC-01~12·ADR-079/WP01~04를 작성했다. [삭제 저장/Tx·checkpoint](design/workflow-deletion-storage/README.md)와
[리뷰 기록](../engineering/WORKFLOW_DELETION_STORAGE_REVIEW.md)은 WUC-01~04·원자 접수·count/closure/workset·
control graph/증거·remediation과 source 12건·기존 수용 계획을 연결한다. 실제 SQL/semantic 수용은 미실행이다.
[재처리 저장/Tx·실행 단계](design/workflow-reprocessing-storage/README.md)와
[리뷰 기록](../engineering/WORKFLOW_REPROCESSING_STORAGE_REVIEW.md)에 WUC-05/08~12·admission/실패 receipt·
child/BindOnce·stable private source·최종 pair/UNKNOWN/ACK·source 12건/기존 수용 연결을 구체화했다.
[Workflow Port/SQL](design/workflow-persistence/README.md)에 WFP-P01~19·receipt/오류·조건부 SQL/제약·전체 writer와
source 10건/기존 수용 계획을 연결했다. [통합 판정](design/workflow-decisions.md)·
[리뷰 기록](../engineering/WORKFLOW_PERSISTENCE_INTEGRATED_REVIEW.md)은 WT-T01~08/WIR-R01~08·문서 보완과 제품/증적 gate를 구분한다.
[Workflow HTTP/DTO 후보 연결](design/workflow-http-dto-review.md)·[리뷰](../engineering/WORKFLOW_HTTP_DTO_REVIEW.md)에
Context의 기존 삭제 registry 재사용·재처리 4개 후보/selector/retry/error Run 연결·C/Q/Result/권위/중계 조건을 고정 연결했다.
후속 [Workflow OpenAPI 후보](design/workflow-openapi-review.md)·[기록](../engineering/WORKFLOW_OPENAPI_REVIEW.md)은 Context public/internal 8개
operation·정적 schema/예제/변이와 Go mapper/원 receipt·private projection을 연결한다.
후속 [Workflow consumer 통합 판정](design/workflow-consumer-review.md)·[기록](../engineering/WORKFLOW_CONSUMER_REVIEW.md)은 source/선언과 실제 소비자·
legacy/원 receipt·불명 pin·Web 오류/abort·child별 projection을 연결한다. 후속 [① identity/hash 논의](design/workflow-identity-policy-review.md)·[기록](../engineering/WORKFLOW_IDENTITY_POLICY_REVIEW.md)은
Member owner·신규 문자열/null·legacy key/profile과 중복 방지 조건의 미채택 후보다. ② binding·③ receipt·④ source pin은 뒤 논의다.
후보 채택/업무 구현은 별도다.
