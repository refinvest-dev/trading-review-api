# Import 계약 후보와 Go 적용 경계

상태: **구현 전 설계 리뷰·제품 후보 미채택·새 업무 코드 없음**.
Context [ADR-076 후보](https://github.com/refinvest-dev/context/blob/09ed625db2e5d82b8308db8aee928678c6df93c5/docs/TRADING_REVIEW_IMPORT_CONTRACT_DRAFT.md),
[request/replay](https://github.com/refinvest-dev/context/blob/09ed625db2e5d82b8308db8aee928678c6df93c5/docs/TRADING_REVIEW_IMPORT_REPLAY_DRAFT.md),
[response/error](https://github.com/refinvest-dev/context/blob/09ed625db2e5d82b8308db8aee928678c6df93c5/docs/TRADING_REVIEW_IMPORT_RESPONSE_DRAFT.md),
[consumer/계획](https://github.com/refinvest-dev/context/blob/09ed625db2e5d82b8308db8aee928678c6df93c5/docs/TRADING_REVIEW_IMPORT_CONTRACT_ACCEPTANCE_DRAFT.md)를 먼저 읽는다.
Go 기준 `e00ee26b05cab9861e733e5eef23726d12c1d5a2`, Context 기존 active 정본 기준 `8351e18e83c981d0199d14c74b165233ce82bd21`와 위 후보 commit을 구분한다.
문서 merge/CI 성공은 정책 채택·Go 업무 구현 전환/운영 인계가 아니다.

## 기존 리뷰와 연결

[Import Domain](importing-domain/README.md)·[9개 Use Case](importing-usecases/README.md)·
[API 매핑](importing-usecases/api-mapping.md)의 IUC-R/IMP-R·미실행 계획을 유지한다.
새 Context 후보는 같은 문제의 검토 진전이며 기존 ID를 새 정책으로 덮어쓰지 않는다.

| Go 리뷰 | Context 후보·검토 진전 | 남은 적용 조건 |
|---|---|---|
| IUC-R01 | IC-P01 filename optional nullable·나머지 다섯 metadata 필수 우선안 | 현재 public required 6개와 Core parser는 그대로. schema/decoder/Unicode·basename·raw 수명 수용 |
| IUC-R02/R03 | IC-P02 생성 exact VersionSet pin·Validate 동일 set 확인, 계산 pin과 실행 정책 구분 | active 설명/코드 차이 통일·exact executable registry·legacy/null·retry 정책 선택 |
| IUC-R04 | IC-P03 operation별 NUL/colon helper 보존·요청 동등성 구체화 | 고정 byte vector·이전 mapping/최초 policy resolve·new/replay의 SQL fence |
| IUC-R05 | IC-P03/P05 known replay와 새 admission·commit 뒤 현재 DTO 조립 | full response/status·fast terminal/삭제/UNKNOWN·기존 consumer 수용 |
| IUC-R06/R07 | IC-P04 role/canValidate additive·TTL 힌트·verified coverage, detection 근거 없으면 null | 기존 schema/actual query·대형 quality bound·quality endpoint/consumer·불변 report mapping |
| IUC-R08/R09 | IC-P01/P03/P06 multipart 양 순서·safe 오류·stream/현재 Guard·멱등 lock 범위 | 실제 stream/read deadline/Close·orphan/UNKNOWN·전체 writer/read snapshot 명세와 경합 검증 |
| IUC-R10 | IC-P05 operation 오류 추가 후보·Retry 410 전용 shape | 후속 schema·message/trace/internal 오류 번역·Restore/SQL 분류 |
| IUC-R11 | raw-only 보존/Session immutable closure·control/요청 count 의미 유지 | 실제 Workflow/모듈 bound capability·같은 Tx/Guard·closure/count·purge proof |
| IUC-R12 | Core TR writer 중단·Go 단일 쓰기·기존 DB TR 소유권 인계 유지 | 기존 smoke와 Go E2E·실제 target/history/authority/운영 gate 구분 |

## Go에서 유지할 경계

- Request/Response는 inbound HTTP, Command/Query/Result는 실제 소비자 port/contract, Aggregate/VO는 Domain이 소유한다.
  같은 shape라고 alias하지 않고 불필요한 wrapper/모든 Use Case interface·BaseAggregate를 만들지 않는다.
- Create/Validate/Retry는 최소 receipt와 현재 Query 조립을 우선 검토한다. public full Session DTO를 receipt로 바꾸지 않는다.
  Upload는 ArtifactView와 Created bool, 삭제는 DeletionView가 실제 소비 의미다. status/header는 Result 밖이다.
- optional filename·target set의 absent/null과 Go zero value를 명시 변환한다. 도메인에 HTTP/JSON map·stream을 넣지 않는다.
  파일 이름이 raw identity/Storage key가 아니며 실제 non-null detection 근거 없이는 후보/coverage에서 추정하지 않는다.
- canValidate는 구조적 snapshot 힌트다. read 권한→validate 권한의 승격이나 current Guard·버전 실행 가능성의 보증으로 쓰지 않는다.
  ACTIVE role inventory·missing과 현재 raw TTL의 의미를 분리한다. equality에서 raw unavailable이다.
- 현재 핀의 정확한 canonical bytes·typed ID/legacy UUID·결과 쌍·hash·ACK/outbox를 보존한다.
  Create 정책 replay에 오늘 current를 다시 넣거나 Validate 기본값으로 Session 버전을 바꾸지 않는다.
- command의 Aggregate 로드는 Store, 순수 조회는 Reader projection이다. Query에서 상태/Dispatch/TTL purge를 실행하지 않는다.
  [ADR-0001](../adr/0001-transaction-bound-capabilities.md)의 Tx-bound 방향을 따르며 Context Tx lookup/업무 DTO의 pgx.Tx는 없다.
- Object/Compute는 Tx 밖, 최종 Guard/멱등·Run/Dispatch/발행 또는 삭제 차단은 필요한 동일 실제 Tx에서 확정한다.
  UNKNOWN에 SELECT 0건만으로 rollback/Object 미참조를 확정하지 않고 원래 key/unique fence로 복구한다.
- expected 오류는 error와 errors.Is/As·safe mapper로 다룬다. Restore 이상·unique/CAS miss·UNKNOWN을 일괄 400/409로 만들지 않는다.
  Retry의 410은 userAction/occurredAt도 필요한 기존 전용 DTO다. raw error/string·SDK 정보를 응답하지 않는다.
- request/중계 timeout·Compute 한 요청·attempt/Run policy·lease·raw TTL을 분리한다. 요청 ctx/JWT를 Worker에 보관하지 않는다.
  commit 뒤 browser abort·응답 조립 실패는 접수 취소가 아니다. 새 CancelImport/ACK disposition·hard deadline은 추가하지 않는다.

위 문장은 기존 Go 규약과 미채택 제품 후보의 적용 방향이다. 실제 함수·Port/adapter·SQL을 미리 생성한 명세가 아니다.
공개 contract가 nested Domain/HTTP DTO를 import하거나 bootstrap이 모듈 내부 HTTP/Application을 직접 조립하지 않게 한다.

## 실제 consumer와 검증 범위

고정 Web src에서 Import 호출을 못 찾았지만 integration harness는 file-first/metadata-last upload·filename·
canValidate/uploadedArtifactRoles·Validate `{}`에 의존한다. 응답을 항상 VALIDATING으로 단정하는 부분도 있다.
이 의존을 제거/수정할 때는 정본 채택·fixture 검증이 필요하며 이번에 구현/harness를 바꾸지 않았다.
Core의 모든 coverage=null을 그대로 복제하는 것과 현재 detection 데이터가 없어 null인 경우를 구분한다.
Quality 전용 route source 부재를 기존 endpoint의 배포/호환 증거로 쓰지 않는다.

Context의 TR-PLAN-IMPORT-CONTRACT-001~024는 **새 미실행 계획**이며 기존 Go IUC-A01~24/IMP-D01~20과
canonical TR-ACC IDs를 대체하지 않는다. 문서/기존 정적 schema/vector/CI는 새 Go semantic 실행 증거가 아니다.
active public/Compute OpenAPI·golden fixture bytes·업무 코드·DDL·실제 DB/환경은 변경하지 않는다.

새 Context 문서 네 개·DECISIONS/API는 현재 integration manifest의 docs/*.md wildcard로 Core snapshot 대상이다.
PR impact plan과 merge 뒤 정본 SHA의 snapshot PR/marker·일치 검증을 구분한다. Go snapshot 체계를 새로 구축하지 않으며
Context 후보를 이 Go 문서에 복사하거나 Core snapshot을 수작업으로 조기 적용하지 않는다.

## 다음 설계 순서

1. [내부 HTTP 초안](importing-http-contract-draft.md)의 9개 operation/profile·정적 예제를 기준으로
   정책/consumer·legacy identity·public 오류 mapping과 authority/control/쓰기 선행 gate를 리뷰한다. ADR-074/075를 자동 채택하지 않는다.
2. 실제 9개 소비자 Reader/Store·admission/publication·Object cleanup·idempotency/control과
   Tx binding·전체 lock graph/closure/count/read snapshot·ID/값 인계를 상세화한다.
3. Worker dispatch/grant/poll/result/publication/ACK의 입력·lease/counter/budget·stream/checkpoint 명세를 작성한다.
4. 확정 범위와 acceptance를 명시해 구현 단계로 전환한다. 일반 다음 요청·초안 merge/CI는 자동 구현 전환이 아니다.
