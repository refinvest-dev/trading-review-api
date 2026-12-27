# Metric·ReviewUnit·Evidence Query

상태: [Use Case 카드](README.md). result-bound selection/역할은 Analysis, immutable Ledger 사실은 Record가 소유한다.
행을 읽고 나서 필터/누락을 제외해 total을 다시 계산하는 흐름은 허용하지 않는다.

## AUC-05 — GetBehaviorMetric

| 항목 | 상세 |
|---|---|
| Query | GetBehaviorMetricQuery: owner scope, AnalysisRunID, MetricDefinitionID |
| Result | BehaviorMetricResult: exact typed variant·definition/version/status/eligibility·counts/scalar inputs/values·근거 binding·원 hashes |
| public | GET `/trading-analysis-runs/{analysisRunId}/metrics/{metricId}` → BehaviorMetric, 200/401/404/409/410 |
| Port | 동일 published result의 typed Metric/selection Reader·현재 Record Guard |

metricId path는 현재 세 definition enum 중 하나다. Root ID/Snowflake·여러 결과의 전역 Metric resource ID로 해석하지 않는다.
동일 definition의 다른 Run/result 값을 섞지 않고 full Metric hash/pins·refs를 검증한 결과를 읽는다.
V1 AVAILABLE real zero와 non-AVAILABLE nullable scalar를 구분한다. internal 값에는 per-currency distribution/pairs·관측/비교 상세가 있어
generic BehaviorMetricValue의 decimal/ratio/percentagePoint/duration/count에 손실 없이 전부 담을 수 있다고 가정하지 않는다.
AP03은 versioned typed public variant와 명시 primary/추가 근거·hash 의미를 권장한다. 현재 scalar 하나를 임의 선택하거나 나머지를 버리지 않는다.
public resultHash·internal metricHash·Analysis resultHash의 대응도 별도 확정한다. Run ID를 internal Metric에 추가한 뒤 hash를 다시 만들지 않는다.
MembershipSummary는 deterministic first page·total/evidenceReference가 필수이나 page 크기/순서/reference의 소비 방법은 불명확하다.
문맥 없는 token을 합성하거나 internal membershipId를 reference와 동일시하지 않는다(AP04).

## AUC-06 — ListReviewUnits

| 항목 | 상세 |
|---|---|
| Query | ListReviewUnitsQuery: owner scope, AnalysisRunID, page/size, optional MetricDefinitionID·public membershipRole |
| Result | ReviewUnitPageResult: result/selection에 고정된 items/order·page/size/total |
| public | GET `/trading-analysis-runs/{analysisRunId}/review-units`, 200/401/404/409 |
| Port | Analysis selection Reader + Record ReadRevisionUnitBatch(RevisionID, bounded exact UnitIDs) |

Analysis가 현재 result의 metric/role 문맥을 해석해 unit dedup·order·page·total을 먼저 결정한다.
동일 unit에 여러 reason/role membership이 있다고 raw membership row 수를 unit total로 쓰지 않는다.
AP04 권장 후보는 metric omitted/role omitted일 때 승인된 result의 outcomeClassifications unit set을 원 manifest 사실에 결합하고,
metric 명시 시 해당 Metric의 membership unit set, role 명시 시 명시 metric 문맥을 요구하는 것이다.
role-only 요청·복수 internal role의 public 매핑/경계·불분명한 문맥은 후속 Context에서 정합화한다. 현재 schema가 둘을 optional로 둔 것을 조용히 거부하도록 구현하지 않는다.
unclassified/out-of-period source unit을 기본 목록에 억지로 포함해 outcome을 BREAKEVEN·0 PnL로 합성하지 않는다.
분류된 UNAVAILABLE와 결과에 classification이 없는 경우를 구분하고 source-only unit의 조회 범위는 Context에서 확정한다.

Record 응답은 exact Revision/Unit 대응·immutable 사실·완전성만 제공한다. Analysis가 원 page 순서로 outcome/Run ID를 결합한다.
누락/다른 Revision이면 저장/일관성 오류로 처리하고 skip/후처리 filter·다른 latest 재조회로 보정하지 않는다.
items/total/현재 parent 접근은 같은 논리 snapshot이다. page 간 고정 snapshot·cursor·새 size cap은 독자 도입하지 않는다.

## AUC-07 — GetReviewUnit

| 항목 | 상세 |
|---|---|
| Query | GetReviewUnitQuery: owner scope, AnalysisRunID, ReviewUnitID |
| Result | ReviewUnitResult: result-bound outcome/analysisRunId + 정확 Revision의 Unit 사실 |
| public | GET `/trading-analysis-runs/{analysisRunId}/review-units/{reviewUnitId}`, 200/401/404/409/410 |
| Port | Analysis Run/result binding + Record GetRevisionUnit(RevisionID, UnitID) |

공개 완료 result의 source manifest membership에 속하는지 확인한다. 같은 문자열 unit ID가 다른 Revision에 있어도 대신 반환하지 않는다.
기간 밖/Metric 미참여 unit도 조회할 수 있는지와 outcome absent projection은 AP04의 source-set 정책에 따른다.
Get에는 metric selector가 없으므로 canonical merged outcome을 쓰고 임의 Metric의 role/reason을 단건 공통 필드로 붙이지 않는다.
openedAt/closedAt nullable·capability/quality·근거 원값을 유지하고 current instrument terms나 result 생성 clock으로 복원하지 않는다.

## AUC-08 — GetReviewUnitEvidence

(후속: [ADR-108](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md)이 응답과 page 단위를 정했고 [격리 구현](../../../engineering/ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md)했다. 아래는 그 전의 검토다.)

| 항목 | 상세 |
|---|---|
| Query | GetReviewUnitEvidenceQuery: owner scope, AnalysisRunID, ReviewUnitID, page/size. 현재 요청에는 metric/selection 없음 |
| Result | ReviewUnitEvidencePageResult: approved 문맥의 membership role + immutable allocation/record/masked snapshot chain |
| public | GET `/trading-analysis-runs/{analysisRunId}/review-units/{reviewUnitId}/evidence`, 200/401/404/409/410 |
| Port | Analysis selection/result Reader + Record ReadRevisionEvidence(RevisionID, UnitID, bounded chain request) |

현재 flat item에는 allocationId가 없고 한 allocation chain의 page 비분리 요구가 있다. AP04와 [LP05](../ledger-contract-review.md)의
versioned selection/bundle 검토가 필요하며 Record가 분석 metric을 해석하는 우회는 하지 않는다.
대형 fan-out·direct evidenceRecordIds·같은 unit의 다른 role/reason을 보존한다. SUPPORTING 기본화·recordId+action 합성 allocation ID,
근거 truncation·멤버 누락을 통한 total 보정·HTTP bundle의 일반 JSON hash로 evidenceHash 대체를 금지한다.
현재 schema를 versioned bundle로 교체하는 것은 이번 카드의 적용 범위가 아니다.
현재 owner/Guard와 retained masking allowlist를 확인한다. Raw-only 뒤 Ledger/Analysis 근거는 보존하되 raw/download URL을 복원하지 않는다.
source row·locator·token·private hash 전체를 로그/trace에 넣지 않는다. 이미 발급된 URL/시작된 조회 철회는 별도 lifecycle 정책이다.
