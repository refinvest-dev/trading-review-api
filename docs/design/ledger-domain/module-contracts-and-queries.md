# Ledger 모듈 공개 계약·Query·발행 소비자

상태: [Domain/모듈 계약 후보](README.md). 실제 public HTTP DTO·새 ingress audience/scope·메서드 구현은 후속이다.
Record contract는 자기 내부 Aggregate/SQL row·pgx.Tx·Compute DTO를 노출하지 않고 필요한 immutable DTO/typed 의미만 제공한다.
module.go가 내부 객체를 조립하고 bootstrap은 공개 binding만 사용한다. Analysis→Record 공개 contract, Record→Analysis 역의존 금지를 유지한다.

## 소비자별 작은 공개 능력

| 소비자 | 능력/입력 후보 | 반환/재검증 |
|---|---|---|
| Record Query application | GetPublishedRevision(owner,id), ListPublishedRevisions(owner,book,page) | PublishedRevisionView/Page·현재 parent/data Guard·exact provenance·bounded snapshot |
| Analysis admission | ResolveAnalysisInput(owner,revisionID) | immutable RevisionDescriptor·exact input/result/manifest/terms/capability·필수 supplement proof |
| Analysis 발행/입력 grant | 기존 lifecycle/Revision Guard 계약의 operation별 재검증 | 현재 data scope 유효성·동일 실제 Tx participation. 저장된 descriptor/허용 bool만 신뢰하지 않음 |
| Analysis evidence query | ReadUnit/ReadEvidenceBundle(owner,revisionID,unitID,page) | Revision-bound unit·allocation/record/masked snapshot bundle, selection role은 Analysis 소유 |
| 재처리 Workflow | 준비 참조 확인·PublishPreparedRevision(plan) 등 필요한 공개 lifecycle 능력 | opaque prepared ref·현재 expected binding·Published/Existing receipt, R2/A2 같은 최종 Tx |
| Analytics input builder | immutable ledger/manifest bounded export 능력 | exact published Revision·V2 보충 입력·byte SHA/size·private artifact 참조 |

표의 메서드는 실제 consumer에 필요한 범위만 분리/직접 주입한다. 같은 signature를 억지 Port/adapter로 복제하지 않는다.
필요 없으면 새 Facade/interface/package를 미리 만들지 않는다. `RevisionDescriptor`는 대량 records/manifest·raw locator를 포함하지 않는다.
owner/id나 PreparedRef는 권한 증명이 아니다. 공개 능력이 현재 DB 권위와 source/target lineage를 확인한다.
business 계약에 기술 scope를 전달하지 않고 composition이 [ADR-0001](../../adr/0001-transaction-bound-capabilities.md)의 같은 Tx capability를 bind한다.

## Query/Result와 public Response 경계

| 기존 public operation | Application 입력/결과 후보 | 응답 조립·실패 |
|---|---|---|
| listLedgerRevisions | ListLedgerRevisionsQuery(owner,bookID,page,size)→RevisionPageResult | 현재 Book/owner/data Guard·stable page/total·불변 Revision summaries. 임의 cursor/새 상한 없음 |
| getLedgerRevision | GetLedgerRevisionQuery(owner,revisionID)→RevisionDetailsResult | exact published descriptor·원 input/version/coverage/quality/lineage. full canonical/manifest를 기본 inline하지 않음 |
| list/getReviewUnit | Analysis query가 analysisRunID·현재 권한/선택 membership과 Record Revision/unit을 결합 | public ReviewUnit의 analysisRunId는 Analysis가 조립. Record Domain에 저장하지 않음 |
| getReviewUnitEvidence | Analysis query가 run→pinned Revision→unit/selection을 확인 후 Record bundle 조회 | membershipRole/exclusionReason은 해당 분석/metric 문맥. allocation chain은 Record가 검증 |

현재 OpenAPI는 `GET /trading-books/{id}/ledger-revisions`, `GET /ledger-revisions/{id}`와
AnalysisRun 하위 ReviewUnit/Evidence 세 경로를 정의한다. 검토한 Core TR source에서 동일 이름의 query 구현을 찾지 못했다.
Go의 Revision 단건·목록은 이후 ADR-103에 따라 [격리 구현](../../../engineering/LEDGER_REVISION_READ_VERIFICATION.md)했다(2026-12-28).
LedgerRevisionStore.find와 Import publication summary가 있다는 사실을 이 public API 전체 구현/배포 증거로 사용하지 않는다.
별도 public GetManifest·Record 조회 endpoint를 이번에 추가하지 않는다. manifest export는 Analytics 소비자의 내부 능력이다.

Query는 Reader projection이며 변경용 Aggregate SELECT와 다르다. 단일 statement/명시 일관된 read snapshot으로
현재 owner/parent/가시성·정확 Revision·page items/total을 결속한다. 빈/초과 page에서도 parent 오류와 정상 []·total을 구분한다.
List의 구체 정렬과 public page 의미는 기존 계약/소비자를 대조해 확정하고 insert order나 opaque ID 숫자 크기를 publication 순서로 추정하지 않는다.
Source createdAt anchor·lineage·quality bounds 등 누락을 임의 default·다른 latest로 채우지 않는다.
public contentHash는 ledgerContentHash, hashSpecificationVersion은 input hash spec의 기존 매핑을 지킨다.
내부 descriptor의 result pair/resultHash를 public DTO에 독자 추가하지 않는다. qualityBase를 완전한 TradingQualityReport로
위장하거나 큰 validationIssues를 임의로 잘라내지 않고, 완전성/응답 상한은 후속 API/consumer 검토에서 확정한다.
foreign/absent·owned data tombstone·stored corruption·capability/input unavailable은 안전한 typed 의미로 구분하고
새 status/error field·공개 메시지는 Context에서 먼저 검토한다. 요청 ctx/trace는 Query 수명에만 참여한다.

## ReviewUnit/Evidence pagination

Analysis는 해당 run의 실제 subject/comparison/excluded/selection boundary membership을 판정하고 Record에 필요한 Revision-bound 참조를 준다.
Record는 client가 임의로 준 membershipRole·다른 run의 unit ID를 신뢰하지 않으며 Analysis Domain/Repository를 역으로 조회하지 않는다.
reconstruction exclusion/data quality와 metric population membership을 같은 enum/필드로 합치지 않는다.

한 allocation의 record/source 근거 chain은 page 경계에서 분리하지 않는다. bundle 단위의 page/total과 stable ordering을 정의하고
한 bundle의 fan-out·metadata bound를 검토한다. 무제한 JOIN/heap 적재·중간 잘라내기로 근거를 누락하지 않는다.
public schema의 한 evidence item과 실제 여러 supporting record/snapshot chain의 조립은 정확 필드/consumer로 상세화해야 한다.
evidenceHash는 승인된 versioned projection/순서로 검증하며 새 임의 hash를 만들거나 raw bytes hash로 대체하지 않는다.
legacy raw-only 뒤 snapshot 조회와 scope 삭제 뒤 조회 불가를 구분한다. 시작된 Query/이미 발급된 grant 철회는 별도 자원 정책이다.

## Publication와 Lifecycle 계약

일반 normalization 발행은 Record가 소유하고 [P12](../importing-persistence/stage-publication-and-ack.md#p12--publish-원자-단위와-receipt)를 따른다.
Workflow 공개 DTO는 내부 Revision/Stage Aggregate 대신 exact prepared identity/input/result pair·expected generation/incarnation을 참조한다.
최종 callback에서 현재 Guard/Run/lease·verified sealed data·Revision/Session/Book pointer·Analysis staging·lineage/ACK를 함께 검증/공개한다.
참여 모듈은 자체 commit하지 않고 외부 Compute/Storage 작업은 미리 Tx 밖에서 완료한다.
DB commit UNKNOWN은 기존 success/receipt/ACK를 원 logical key와 권위 fence로 복구한다. prepared ref만 가지고 published로 표시하지 않는다.

읽기용 Revision DTO를 장기 보관한 뒤 Analysis admission/발행/grant 발급 권한으로 재사용하지 않는다.
현재 data Guard와 source scope를 operation별 확인하며 raw-only 삭제만으로 보존 입력의 새 분석을 차단하지 않는다.
정상 access·삭제 control·purge checkpoint의 권한과 수명은 [통합 판정](../importing-decisions.md)을 따른다.

근거: [현재 public API](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/openapi/core-api.yaml)·[API §5/7](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md)·
[Core Store](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/ledger/LedgerRevisionStore.kt)·[Publication summary Reader](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingLedgerPublicationReader.kt)·[Publication DTO](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/ledger/LedgerPublication.kt)·
[Analytics protocol](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md)·[Analytics input](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md).
