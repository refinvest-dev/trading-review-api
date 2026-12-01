# Import 조회·삭제 Use Case

[공통 기준](README.md)과 [API 매핑](api-mapping.md)을 함께 읽는다. Query는 Dispatch/상태/TTL purge를 실행하지 않는다.

## GetImportSession

[격리 Query 구현·PostgreSQL 검증](../../../engineering/IMPORT_SESSION_QUERY_VERIFICATION.md)을 참고한다.

입력은 검증된 Actor·SessionID, Result는 immutable ImportSessionView다. command key/body는 없다.
Reader는 owner·현재 Account/Book/Session Guard와 status·artifact 최대 두 개·발행된 Revision 참조/quality를 일관되게 읽는다.
Domain Aggregate/Storage key·DEK·Run dispatch/lease·raw JSON 결과를 HTTP에 직접 노출하지 않는다.

ACCEPTED는 실제 publication의 non-null quality와 createdLedgerRevisionId가 필요하다. 조회에서 누락된 report를
0/빈 배열로 합성하거나 Book latestRevision으로 다른 Session의 report를 대신하지 않는다.
REJECTED는 failure와 qualitySummary key가 있고 완전 report가 없으면 null이다.
PROCESSING_FAILED는 failure가 필요하고 success Revision은 없다. 아직 계산하지 않은 값과 실제 0을 구분한다.
현재 계산할 rawReparseAvailable은 조회 시각과 expiry·상태/차단 조건을 반영한 값이며 향후 admission 보증이 아니다.
raw가 사라져도 보존 대상 Ledger/Analysis·snapshot 조회를 raw TTL 하나로 모두 차단하지 않는다.

absent/foreign은 404, 소유자의 삭제 scope는 410이다. dependency/Restore 손상은 404/빈 결과가 아니다.
현재 Core는 read-only Tx에서도 여러 SELECT로 parent·Session·publication을 읽는다. READ COMMITTED의
문장별 snapshot 때문에 일관성이 자동 보장되지 않는다. Go는 단일 statement projection 또는 명시 snapshot/재검증 전략을
저장 설계에서 정한다. 삭제 commit 뒤 시작한 새 정상 조회를 차단하되 이미 시작한 응답의 철회를 보장한다고 하지 않는다.
polling은 Compute HTTP를 직접 대리 호출하지 않는다.

수용: 다섯 status/nullability, raw-only 뒤 결과 유지, absent/foreign/owned 삭제,
조회 중 publication/삭제 경합, 저장 report 손상과 허용 필드만 노출.
[source Get](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/get/GetTradingImportSessionService.kt), [response mapper](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingImportSessionResponse.kt), [view](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/importsession/TradingImportSessionView.kt).

## ListImports

입력은 Actor·BookID·Page·Size, Result는 `ImportPage{Items, Page, Size, Total}` 후보다.
기본 page=0/size=20, page>=0·size 1~100을 유지하며 page*size의 정수 overflow를 checked 처리한다.
새 임의 상한/cursor/filter/전체 이력 조회를 추가하지 않는다. 빈 Items는 []로 응답한다.

현재 parent owner/Guard를 확인하고 허용 Session의 현재 view를 bounded page로 읽는다.
page items/count/parent scope·각 accepted quality의 일관성을 명시한다. N+1 full Aggregate/Run history 로드 대신
같은 의미의 projection/batch를 검토하며 현재 Core의 Session별 publication 조회를 그대로 강제하지 않는다.
페이지 사이 변경을 frozen snapshot처럼 약속하지 않는다. 현 [목록 SQL](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/TradingImportSessionJpaStore.kt)은
`createdAt DESC, id DESC`와 deletionPending=false를 사용한다. 이 순서를 보존하는 우선안이며
parent/삭제 필터·count snapshot을 묶는 실제 SQL은 후속이다.
공개 page metadata와 wire 이름은 보존하며 기능 없는 Reader/Store 메서드를 생성하지 않는다.

수용: 빈/마지막/대형 offset·범위 밖 page 입력, 부모 삭제/다른 owner,
publication/삭제 중 count/items의 합의된 일관성과 nil/누락 값 매핑.
[source List](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/list/ListTradingImportsService.kt), [controller](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingBookImportController.kt).

## GetImportQualityReport

입력은 Actor·SessionID, Result는 검증·발행 또는 정본이 허용한 완전한 QualityReportView다.
현재 계약은 200 TradingQualityReport, 아직 결과가 없으면 **409 RESULT_NOT_AVAILABLE**다.
REJECTED Session.qualitySummary=null이 이 endpoint의 200 null을 허용한다는 뜻은 아니다.
source rejection으로 report가 없으면 상태 조회의 failure/null과 별도 quality 조회의 unavailable을 구분한다.

Get과 같은 owner/부모 Guard·삭제 우선권을 적용하고 Session에 연결된 authoritative report를 읽는다.
report의 row/issue/capability·reconciliation은 Compute 산출 검증 결과이며 Go가 재계산/정상 빈 값으로 대체하지 않는다.
기존 schema의 validationIssues 등 배열에 페이지/개수 상한이 없으므로 임의 잘라내거나
페이지 wrapper로 바꾸지 않는다. bounded 응답/저장 projection 방안과 필요 계약 변경을 리뷰한다.
큰 계산 payload 전체를 API Result로 반환하는 요구사항은 아니다.

현재 고정 Core application/port/web source 검색에서는 전용 Use Case/`/quality-report` route를 찾지 못했다.
Session의 published report 매핑이 해당 endpoint 구현을 증명하지 않는다. Go의 이 카드는 정본상 필요한 미구현 surface의 설계다.
과거 endpoint가 실제 배포됐다는 추정으로 포팅 완료를 표시하지 않는다.

수용: accepted exact report, rejected-null·nonterminal·processing failure의 unavailable,
다른 Session/latest report 혼합 금지, 원문 진단/filename 미노출, 조회 중 삭제.
[정본 endpoint](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/openapi/core-api.yaml), [Session mapper의 현재 report 처리](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingImportSessionResponse.kt).

## DeleteSourceArtifact

입력은 Actor·ArtifactID·Key, Result는 DeletionView, public은 202 DeletionRequest다.
범위는 **raw-only**다. 기존 Revision/Analysis·근거 snapshot은 보존하고 Artifact 최소 metadata와 raw 사용 불가를 표시한다.
ArtifactID에서 Session/Book/Account chain을 권한 범위 내 해석하며 client가 SessionID/owner/count/generation을 선택하지 않는다.

짧은 Tx에서 현재 scope Guard lock·소유권/target·기존 request/replay를 확인하고 해당 raw 접근/새 grant·실행을 차단한다.
Raw Scope generation·DeletionRequest·요청 시점 count/checklist·필요 Session/Run 무효화와 key mapping을 원자 저장한다.
정규화 진행 중이면 lifecycle SOURCE_ARTIFACT_DELETED로 PROCESSING_FAILED·Compute 취소/늦은 결과 차단을 연결한다.
이를 Book 전체 generation 무효화·이미 발행된 Ledger/Analysis 삭제로 확대하지 않는다.
현 source는 Session.deletionGeneration을 증가시키므로 input source generation과 현재 Raw/Book Guard의 구체 SQL 연결은 후속이다.

Object/DEK/Compute 취소·purge는 Tx 밖 Worker가 checkpoint로 재개한다. 실제 부재를 검증해야 COMPLETED이며
202/취소 요청 수용/TTL만으로 완료로 바꾸지 않는다. raw는 backup 제외라는 정본과 backup 상태의 해당 여부를 대조한다.
현재 source의 fixed affected count(artifact 1, 나머지 0)는 raw scope용이며 subtree count나 실제 부재의 증명이 아니다.

같은 key/target과 기존 동일 scope 요청의 replay는 former owner의 DeletionRequest 권한 경로다.
정상 Artifact lookup이 이미 차단됐다고 이 control replay를 무조건 410으로 막지 않는다.
반대로 부모/더 넓은 삭제와 겹칠 때 target/권한을 생략한 새 request 생성도 허용하지 않는다.
멱등 row를 먼저 잡는 기존 source와 일반 command의 parent-first 순서 차이는 전체 lock graph로 검토한다.
stale target/retention·삭제 overlap 오류의 정확한 매핑과 operation별 410 누락은 API 리뷰다.

수용: accepted raw-only에서 결과 보존, 실행 중 삭제/늦은 결과, 동일 scope replay·상위 삭제 overlap,
DB 실패 전체 rollback·Object/키 일부 실패·worker 재시작·형식상 DELETED와 실제 부재 구분.
[source raw delete](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/deleteartifact/DeleteTradingSourceArtifactService.kt), [정본 Lifecycle](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_DATA_LIFECYCLE.md).

## DeleteImportSession

입력은 Actor·SessionID·Key, Result는 DeletionView이며 public 202다.
범위는 Session raw/source/evidence/record와 해당 membership을 포함한 immutable Revision·종속 Analysis/result다.
공유 record·다른 Session과 겹치는 Revision/Lineage가 있으면 요청 scope의 정본 closure를 inventory/checklist로 확정한다.
단순 Session row DELETE·raw-only·Book 전체 삭제로 치환하거나 immutable Revision의 일부 membership만 제거하지 않는다.

Workflow가 하나의 실제 Tx를 소유하고 TradingRecord Guard/Generation/Tombstone·DeletionRequest/count/checklist와
Analysis의 필요한 차단/취소 상태를 모듈 공개 capability로 원자 반영하는 목표다.
Workflow는 자체 Aggregate/진행 엔진을 추가하지 않고 모듈 상태/checkpoint를 사용한다.
request-time count는 전체 참여 writer가 같은 scope lock을 지켜야 고정된다. READ COMMITTED SELECT 여러 개만으로
정확성을 선언하지 않는다. 실제 closure/count SQL·잠금·모듈 contract는 저장/Workflow 상세화의 gate다.

이 Tx commit 뒤 정상 admission/retry/publication/새 조회는 차단한다. 기존 Scope의 Run·Compute·Object·권한/키·DB purge를
후속 Worker가 수행하고 checklist의 실제 부재 확인 뒤 완료한다. 실패는 기존 차단을 풀지 않는다.
이미 시작한 조회/발급 grant 철회는 lifecycle 정책·redemption 검사와 함께 다룬다.
기존 DeletionRequest 조회/replay는 정상 Session API와 다른 control 경로로 보존한다.

동일 key/target 또는 이미 있는 scope request는 기존 DeletionView로 수렴해야 하며 count를 현재값으로 재계산하지 않는다.
부모/child overlap과 tombstone purge 후 control의 권한/보관은 [Account/Book control 설계](../account-book-storage/control-and-overlap.md)와 정본을 따른다.
현 Core service가 한 모듈의 Session.update와 inventory/deletion insert를 묶는 사실을 목표 교차 Workflow 완료로 해석하지 않는다.
request cancel/UNKNOWN은 rollback 확정 여부를 구분하고 commit 이후 browser abort로 삭제를 취소하지 않는다.

수용: 다른 owner/삭제된 parent, count 동시 변경, Analysis 발행/재처리/다른 삭제와 경합,
Record 성공 후 Analysis 실패 전체 rollback, commit UNKNOWN·같은 key replay,
purge 부분 실패와 재시작·최소 control 보존·완료 후 실제 부재.
[source Session delete](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/delete/DeleteTradingImportSessionService.kt), [정본 persistence](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_PERSISTENCE.md).
