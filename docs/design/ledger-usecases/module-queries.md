# Analysis 소비자를 위한 Record 조회 카드

상태: [Use Case 후보](README.md)의 LUC-03~06. public Analysis API의 전체 Use Case/새 HTTP endpoint를 Record에 만드는 명세가 아니다.
Analysis가 run/metric 선택 문맥을 검증하고 Record는 현재 owner/data Guard·Revision membership·불변 근거를 확인한다.

## LUC-03 — ReadRevisionUnitBatch

| 항목 | 상세 |
|---|---|
| caller/목적 | Analysis ListReviewUnits가 자기 page에 선정한 unit들을 Record에서 읽음 |
| Query | ReadRevisionUnitBatchQuery: owner scope, 정확 RevisionID, bounded unique ReviewUnitID 목록 |
| Result | RevisionUnitBatchResult: 요청 ID에 대응한 immutable unit views·완전성. Analysis page/total/role은 미포함 |
| Port | 공개 Revision/Unit Reader·현재 data Guard, bounded GetByIDs projection. Analysis 내부 Repository/selection ref 해석 없음 |
| 불변식 | 모든 ID가 같은 Revision membership에 존재·다른 Book/unit 혼입 없음·요청 순서/ID 대응·누락 오류 |

Analysis는 완료된 해당 run의 metric/role selection에서 page와 total·순서를 먼저 계산한다.
Record에는 그 page의 unit ID만 전달하고 Analysis가 원 selection 순서/문맥으로 조립한다.
metricId/membershipRole이 없을 때 population도 Analysis 소유다. Record가 ALL/SUPPORTING을 추정하거나
자기 Query에서 Analysis selection ref를 검증/조회하는 구조를 만들지 않는다. client의 ID만으로 권한이 되지는 않는다.
Record가 누락 unit을 건너뛰고 Analysis total을 줄이거나, Record에서 먼저 page한 뒤 Analysis filter를 적용하지 않는다.
정확 count/page와 unit/현재 Guard는 공통 read snapshot/불변 published membership 정책에 맞춰 검증한다.
서로 다른 READ COMMITTED SELECT를 자동으로 같은 snapshot이라고 하지 않는다. 필요 read binding은 별도 설계·검증한다.
이 카드가 private export의 전체 Revision 순회를 정의하는 것은 아니다. 그 능력은 별도 bounded read contract로 재사용할 수 있다.

## LUC-04 — GetRevisionUnit

| 항목 | 상세 |
|---|---|
| caller/목적 | Analysis GetReviewUnit의 정확한 unit 값 조회 |
| Query | GetRevisionUnitQuery: owner scope, pinned RevisionID, ReviewUnitID |
| Result | RevisionUnitResult: source-derived unit ID·instrument/direction·nullable time/quantity/outcome·status/capability/quality·근거 참조 |
| 현재성 | published Revision·owner/Book/data Guard, unit membership와 참조 완전성 |
| 금지 | body의 analysisRunId 저장·같은 문자열 ID를 다른 Revision에서 대체 조회·unknown 값을 0으로 합성 |

Analysis는 caller의 AnalysisRun이 가리키는 Revision을 먼저 확인하고 결과에 그 run ID를 결합한다.
Record가 모든 AnalysisRun의 존재/권한을 역조회하거나 Domain Result를 public ReviewUnit DTO로 alias하지 않는다.
같은 ReviewUnitID가 다른 Revision에도 있을 수 있으므로 query identity는 RevisionID와 함께 사용한다.
raw-only 뒤 불변 unit은 보존되지만 data scope 삭제면 접근을 차단한다. Query 재사용이 future admission/grant 권한은 아니다.

## LUC-05 — ReadRevisionEvidence

| 항목 | 상세 |
|---|---|
| caller/목적 | Analysis GetReviewUnitEvidence가 선택 unit의 allocation→record→snapshot chain을 읽음 |
| Query | ReadRevisionEvidenceQuery: owner scope, RevisionID, ReviewUnitID, 승인한 page/ordering 조건 |
| Result | RevisionEvidencePageResult: allocation ID와 값·연결 record/snapshot bundle·total/projection version·검증한 hash 근거 |
| 검증 | unit allocation·record가 같은 Revision membership, source snapshot·Artifact/row/hash/allowlist·현재 data Guard |
| 응답 조립 | Analysis가 membershipRole/exclusionReason을 결합. 원본 CSV/full identifier·Object/DEK/locator 제외 |

Record 내부 Result의 allocation ID/근거 집합과 현재 flat public DTO는 shape가 다르다. req/res mapper가 관계를 임의 추정하지 않는다.
한 allocation의 chain을 page 경계에서 나누거나 잘라내지 않는 조건과 현 page/size/total의 상세 조립은 [LP05](api-mapping.md#lp05--evidence-page와-allocation-bundle)가 미채택으로 다룬다.
작은 page여도 한 allocation의 fan-out이 클 수 있어 bundle size·iteration/serialization budget을 별도로 확인한다.
approved evidenceHash projection/order가 없으면 자체 임의 hash를 추가하지 않는다. rawOnly 뒤 retained snapshot/현재 rawAvailability와
scope 자체 purge를 구분하고, `rawAvailability=AVAILABLE`을 raw URL·재해석 권한 발급으로 바꾸지 않는다.

## LUC-06 — ResolveAnalysisSource

| 항목 | 상세 |
|---|---|
| caller/목적 | Analysis admission이 Run/dispatch·입력 artifact를 만들기 전에 분석 가능한 source를 고정 |
| Query | ResolveAnalysisSourceQuery: owner scope, 정확 RevisionID·필요한 consumer/version 요구 |
| Result | AnalysisSourceResult: Revision/Book identity·input/content/manifest hash·exact result/schema/terms·capability·보충 입력 completeness/proof·불변 내용 참조 |
| 거절 | 보충 입력 없는 V1/legacy/불일치·삭제·unsupported pin·저장 손상. 0/record 추정으로 분석 입력 합성 금지 |
| 금지 | Query 안 Run/Artifact 생성·signed grant·Compute 제출·raw 재업로드·새 Revision 발행 |

V2이며 0 unit인 경우 supplement row도 0개일 수 있다. exact schema/result pair와 complete proof로 판정한다.
이 일반 경로는 published Revision만 허용한다. Workflow의 private R2 입력은 별도 reprocessing-bound 능력이며 이 Query의 staging 허용 옵션으로 대체하지 않는다.
모든 unit/allocation의 직접 근거·실제 배분 금액을 불변 저장에서 가져오고 capability snapshot만으로 source 내용을 신뢰하지 않는다.
정당한 raw-only 삭제는 이 보존 입력의 새 분석을 막지 않는다. Run/admission·grant/발행 단계에서는 현재 data Guard를 다시 확인한다.
이 DTO를 보관해 미래 write 허가로 쓰지 않는다. authority/현재 Member 상태의 write 선형화가 해결됐다고 하지 않는다.

Analysis는 별도 준비 command에서 Record의 bounded read/export capability를 소비해 두 immutable input artifact를 만든다.
Ledger/Manifest bytes·SHA/size·서로 다른 content/input hash를 pin하고 외부 Storage I/O는 DB Tx 밖에 둔다.
Record 조회 callback이 Artifact/DEK/URI·SDK stream을 장기 보관하거나 내부 Root/SQL handle을 Analysis에 넘기지 않는다.
실제 stream/iterator를 제공할 때는 ctx/Close·callback 동기 수명과 immutable snapshot/proof를 명시하고 caller가 완료 전 join한다.

근거: [public Analysis/Evidence API](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/openapi/core-api.yaml)·[API §7](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_API.md#7-evidence-query)·
[Analytics input](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md)·[V5 관계](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V8 supplement](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·
[검증/참조 SQL](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[Ledger Domain 경계](../ledger-domain/module-contracts-and-queries.md).
