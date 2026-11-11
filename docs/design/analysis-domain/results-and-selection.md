# 불변 AnalysisResult·Metric·Finding·selection

상태: [Analysis Domain 설계 후보](README.md). [Result integrity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md)가 정본이다.
Go에 계산 엔진·임의 public DTO/hash projection을 추가하지 않는다.

## Result descriptor와 불변 item

Run은 검증된 result handle/hash/version/구조 counts만 보유한다. 대량 section item은 result-bound 별도 저장/Reader로 조회한다.
Metric의 scalarInputs/pairs/reference 집합도 클 수 있으므로 한 row/struct면 작다고 가정하지 않는다.
완전 내용은 immutable stage의 bounded 순회/index로 검증·조립하며 Run이나 장기 heap 배열에 함께 적재하지 않는다.
full DTO가 필요한 조회도 승인된 payload/직렬화 budget 안에서 완전성을 유지해야 한다.
Result는 독립적인 수정 Use Case가 없는 immutable 모델이며 부분 저장이 일반 조회에 공개되지 않는다.
Compute descriptor/payload DTO, persistence row/JSON과 Domain descriptor는 분리한다. 임의 opaque JSON bag을 Domain 전체 모델로 쓰지 않는다.

| V1 section | identity·역할 | 불변식 |
|---|---|---|
| OUTCOME_CLASSIFICATIONS | reviewUnitId·LOSS/WIN/BREAKEVEN/UNAVAILABLE·nullable exact PnL/currency·membership | 다중 Metric이 같은 unit을 분류하면 동일 projection만 merge. 충돌은 RESULT_ITEM_CONFLICT |
| OBSERVATIONS | observationId·definition/version·subject/time/scalar inputs·relation/membership refs | 정본의 사건 시각. 생성/수신 clock으로 대체 금지 |
| METRICS | 정확히 세 Metric ID·definition/version/status/eligibility·typed values/counts/scalar inputs | 각 metricHash·typed variant·capability/refs·nullable 구조 검증 |
| RELATIONS | lossUnit:ENTRY_WITHIN_WINDOW_AFTER_LOSS·candidate/선정 role와 시간·membership refs | 후보/선택 경계 유지. 모두 같은 source/result의 unit에 귀속 |
| EVIDENCE_MEMBERSHIPS | metricId:reviewUnitId:role:reasonOrEmpty·allocation/record/snapshot refs | identity 중복은 내용 같아도 거절. 여러 exclusion reason은 reason별 membership |
| FINDINGS | findingId·후속 rule set의 item | TRADING_FINDING_RULES_DISABLED_V1에서는 정확히 [] |

위 item ID는 versioned semantic identity다. Snowflake로 재발급하거나 colon split 후 일부를 버리지 않는다.
다른 result/metric의 같은 문자열 ID를 혼동하지 않도록 모든 저장/조회 키를 result/version 문맥에 bind한다.
Unit/Allocation은 Record 소유이며 Analysis는 자기 result의 outcome/selection/근거 연결만 소유한다.

## Metric·Finding·count

세 Metric은 ENTRY_WITHIN_WINDOW_AFTER_LOSS, INITIAL_EXPOSURE_CHANGE_AFTER_LOSS,
WIN_LOSS_HOLDING_DURATION_DIFFERENCE이며 definition/version/config를 고정한다.
값은 exact Decimal·reduced rational(양수 denominator·zero=0/1)·정본 duration 단위와 nullable 의미를 유지한다.
AVAILABLE zero와 MISSING_CAPABILITY/null은 다르다. incomplete/ambiguous source unit을 Go가 계산 대상에 승격하지 않는다.
Metric마다 population anchor/비교군이 다르므로 eligible/excluded counts를 Metric 간 합쳐 공통 모집단으로 만들지 않는다.
각 Metric의 populationCount=eligibleCount+excludedCount는 검증한다. requiredCapabilities는 definition별 요구 집합이며
manifest의 global capability를 그대로 복사한 값이 아니다.
복수 exclusion reason count의 합이나 evidenceMembershipCount가 excludedCount와 같아야 한다는 제약을 만들지 않는다.
result counts는 section 길이이며 population 통계가 아니다. zero-unit/zero observation에서도 V1 metricCount=3·findingCount=0일 수 있다.

FindingEligibility는 별도 샘플/상태 gate이며 V1 disabled rule set의 Finding을 생성할 권한이 아니다.
public Finding schema가 존재해도 현재 protocol의 findings=[]를 바꾸지 않는다. 미래 rule set은 exact version과 새 Run이 필요하다.
영향/심리·인과관계나 confidence를 Go에서 추가하지 않는다. 당시 result의 definition·explanation 의미를 보존한다.

## 내부 근거 그래프와 public role은 다르다

Result chain은 Metric→Observation/Relation/Membership→ReviewUnit→Allocation→Record→Snapshot이다.
직접 evidenceRecordIds처럼 allocation이 없는 정당한 참조도 있으므로 모든 참조에 가짜 allocation을 만들지 않는다.
membership.allocationRecordIds는 allocationId이며 execution/tradingRecordId가 아니다.
snapshot은 retained masked evidence다. raw bytes를 요구하거나 raw-only 뒤 다운로드 grant를 복구하지 않는다.

| 구분 | 현재 role/의미 | 결합 책임 |
|---|---|---|
| Engine | SUPPORTING/EXCLUDED_CANDIDATE 등 계산 모델 | Compute가 정본 projection으로 변환 |
| Internal result membership | SUBJECT, COMPARISON, EXCLUDED, RELATION_CANDIDATE, RELATED_ENTRY, PRIOR_BASELINE, SELECTION_BOUNDARY | Analysis의 result-bound selection·정확한 refs |
| Public evidence | SUPPORTING, COMPARISON, EXCLUDED_CANDIDATE, SELECTION_BOUNDARY | 승인된 public mapping. 내부 7종을 무조건 4종으로 cast하지 않음 |

정본 projection에서 Engine SUPPORTING→SUBJECT, EXCLUDED_CANDIDATE→EXCLUDED다.
선정 entry는 RELATION_CANDIDATE에 RELATED_ENTRY도 갖고 prior baseline은 다른 role과 함께 존재할 수 있다.
따라서 (Run,unit)만으로 단일 role/reason을 결정하지 않는다. 여러 reason membership을 하나로 collapse하면 identity/count/hash가 바뀐다.
public은 현재 evidenceReference/MembershipSummary를 요구하지만 internal protocol은 explicit membership graph를 사용한다.
임의 opaque token을 발급하거나 internal membershipId를 public reference와 동일하다고 선언하지 않는다.
이 mapping과 현재 evidence 요청의 metric selector 부재는 [LP05](../ledger-contract-review.md)·AND-R07에서 후속 Context/consumer 검토한다.
public BehaviorMetric의 id/analysisRunId/resultHash·generic value와 internal typed Metric의 metricId/metricHash는
별도 projection이다. public resultHash에 metricHash를 그대로 대입한다고 확정하거나 Run ID를 원 Metric에 붙인 뒤
metricHash를 재계산하지 않는다. 각 필드의 의미·typed value/nullable 매핑을 다음 API 카드에서 대조한다.

## selection page와 Ledger batch

Analysis가 result·metric·role/reason 문맥에서 membership을 선택하고 승인된 unit dedup·order·page/total을 결정한다.
한 unit에 여러 membership이 있는 경우 unit list total은 raw membership row 수가 아니라 승인된 unit 선택 의미다.
전체 group을 heap에 적재하거나 Record page를 받은 뒤 metric 필터를 걸어 total을 보정하지 않는다.
Record에는 bounded exact UnitIDs+RevisionID를 전달하고 원 순서로 대응시킨다. 빠진 unit/다른 Revision/완전성 오류를 skip하지 않는다.
서로 다른 selection 조회 사이의 cache key에도 Run/result/config·문맥을 반영한다. 식별자/reference 자체는 접근 권한이 아니다.

Evidence는 allocation group의 원 identity/완전 chain을 유지해야 한다. 현재 flat page를 nested bundle로 바꾸는 것은 LP05 미채택 후보다.
metric별 role·boundary·direct refs·fan-out을 담을 수 있는 public mapping이 먼저 필요하다.
새 selector/path/version/error를 Go에서 임의 채택하지 않는다. 같은 result라도 query serialization order와 canonical hash order를 구분한다.

## 독립 검증과 hash

Compute의 HTTP COMPLETED나 expected count만 신뢰하지 않는다. descriptor의 Run/job/attempt/generation·input/config/version/pair를
확인하고 negotiated bytes/media/identity encoding·SHA를 bounded spool에서 검증한 뒤 strict schema를 읽는다.
고정 stage incarnation을 seal한 뒤 실제 sections/counts/metric hashes·참조 closure·section digests/evidenceHash·manifest/resultHash를 검증한다.
검증과 공개 사이 append/delete가 불가능한 stage checkpoint가 필요하다. generic VALIDATED flag만으로 대신하지 않는다.

evidenceHash는 EVIDENCE_MEMBERSHIPS section hash, resultHash는 정확한 digest manifest hash다.
metricHash는 metricHash만 제거한 전체 typed Metric의 hash다. logical result는 job/Run/attempt/generation·payload/grant·clock/delivery metadata를 제외한다.
반면 inputHash는 Revision/artifact identity를 포함하므로 두 해시의 제외 규칙을 섞지 않는다.
JCS/정본 array order·UTF-16 string order·canonical decimal/rational·safe integer/duplicate key 제약을 적용한다.
Go string `<`/sort.Strings와 encoding/json만으로 정본 Unicode order/bytes가 보장된다고 가정하지 않는다.
Count/digest를 받은 데이터에 맞춰 고친 뒤 검증하거나 부분 section 성공·overflow 값을 0으로 바꾸지 않는다.
검증된 payload라 해도 현재 Guard/attempt fence 아래 최종 Tx가 commit되기 전에는 공개 result가 아니다.
