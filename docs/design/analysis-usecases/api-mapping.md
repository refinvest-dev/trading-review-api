# Analysis API 매핑·AP 후보

상태: **Go 매핑/Context 후속 리뷰 후보·미채택**. current public/Compute OpenAPI·계산/hash/state·runtime은 변경하지 않는다.
정본: [public schema](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/openapi/core-api.yaml)·[API](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_API.md)·
[Analytics protocol](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md)·[result integrity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md).

## 현재 operation과 response

아래는 기존 선언을 그대로 대조한 표다. 누락 status를 이 문서만으로 추가한 것이 아니다.

| AUC/operationId | 현재 path | 현재 responses |
|---|---|---|
| 01 runTradingAnalysis | POST /ledger-revisions/{ledgerRevisionId}/analyses | 202,400,401,403,404,409,410,422,503 |
| 02 pollTradingAnalysisStatus | GET /trading-analysis-runs/{analysisRunId} | 200,401,404,410 |
| 03 listTradingAnalysisRuns | GET /trading-books/{tradingBookId}/analysis-runs | 200,401,404 |
| 04 getTradingReview | GET /trading-analysis-runs/{analysisRunId}/review | 200,401,404,409,410 |
| 05 getBehaviorMetric | GET /trading-analysis-runs/{analysisRunId}/metrics/{metricId} | 200,401,404,409,410 |
| 06 listReviewUnits | GET /trading-analysis-runs/{analysisRunId}/review-units | 200,401,404,409 |
| 07 getReviewUnit | GET /trading-analysis-runs/{analysisRunId}/review-units/{reviewUnitId} | 200,401,404,409,410 |
| 08 getReviewUnitEvidence | GET /trading-analysis-runs/{analysisRunId}/review-units/{reviewUnitId}/evidence | 200,401,404,409,410 |

POST body는 analysisConfig 필수·analyticsVersionSet optional nullable·publishAsLatest optional default=true다.
Cookie/CSRF·PublicIdempotencyKey는 브라우저→Core 계약이며 내부 Go 인증 header로 복사하지 않는다.
metricId path는 세 definition enum, Unit list의 metricId/membershipRole은 둘 다 optional이다.
page default=0·size default=20/max=100, PageMetadata는 page/size/total 필수다.
Evidence 요청에는 metric selector가 없고 Get Unit도 metric 문맥을 받지 않는다.
(후속: 08의 응답은 [ADR-108](https://github.com/refinvest-dev/context/blob/6b0a1c7659a7ab0805b34089afa4467bc27e6e99/docs/TRADING_REVIEW_UNIT_EVIDENCE_POLICY.md)이 교체했고 [구현](../../../engineering/ANALYSIS_UNIT_EVIDENCE_READ_VERIFICATION.md)은 그것을 따른다.)

## 계층별 변환

| 입력/출력 | 실제 담을 의미 | 제외 |
|---|---|---|
| API Request DTO | path/body/query/header의 wire 형식·omitted/null·strict validation | body ownerId·내부 DB/Compute model |
| Command/Query | typed IDs·검증한 owner scope·업무 request semantics·command key | raw JWT/cookie·http.Request·Tx/SDK |
| Application Result | immutable projection·New/Replay/Existing·원 publication/admission receipt | HTTP status/header·safe message 문구·오류를 담은 success |
| API Response DTO | 현재 required/nullable/opaque ID·승인된 exact decimal/rational/time/page | Domain snapshot·row JSON·원문 Error()·compute DTO 직렬화 |

서버가 mandatory field를 만들 근거가 없으면 0/빈 목록/현재 clock으로 성공시키지 않는다.
다음 후보의 채택·consumer/legacy 수용 전에 Go mapper/handler에서 임의 보정하지 않는다.

## AP01 — admission identity·원 pin·publish 의도

우선 후보는 same public key의 semantic request를 최초 pin으로 비교하고 새 key/logical admission도 exact source binding을 확인하는 것이다.
omitted/null VersionSet는 동일 server-selection 의도, publishAsLatest omitted/true는 동일 의도로 검토한다.
명시 version과 omitted의 같은 key 동등성·AP/DB의 VersionSet hash projection·owner scope·삭제 proof 의미는 정본에 정확히 등록해야 한다.
다른 Revision의 content/hash가 같다고 원 Run을 재라벨하거나 logical key에 새 필드를 독자 추가하지 않는다.
최초 publish 의도는 불변이며 같은 key 다른 값은 conflict, 다른 key의 다른 publish 의도도 기존 pointer의 암묵 변경 대신
명시 conflict/별도 전환 설계를 권장한다. 새 code/endpoint를 이 문서에서 만들지 않는다.
same-key terminal replay와 새 사용자 요청/failed logical key의 재접수·Run/Job lineage는 별도 확정한다. Compute attempt retry와 혼동하지 않는다.
대안은 source/intent를 포함한 versioned 새 logical identity다. 기존 mapping·hash/멱등 receipt·legacy 인계가 필요해 자동 변경하지 않는다.

## AP02 — Review 전역 count·quality·createdAt

현재 Review의 필수 전역 count는 Metric별 다른 period anchor/모집단에서 공통 통계로 정의되지 않았다.
우선 후보는 versioned Review에서 per-Metric counts를 권위로 두고 미정의 전역 count를 분리/제거하는 것이다.
대안은 새로운 공통 모집단 정의를 명시 version/hash/Compute 계약으로 추가하는 것이며 단순 union/sum은 대안이 아니다.
현재 schema는 유지한다. 기존 payload/consumer 의미와 source 존재를 조사한 뒤에만 변경한다.
quality는 원 Revision의 완전 report, Review createdAt은 Go 결과의 최초 성공 publication Tx에 저장한 stamp를 쓰는 방향을 제안한다.
실제 commit 벽시각·Compute transport createdAt·observation time과 다르며 legacy 응답/저장 근거가 필요하다.
lineage는 검증된 ordinary known-none과 미확인 legacy를 구분하고 []/null을 추정하지 않는다. LP01/03과 같은 원칙이지 자동 채택이 아니다.

## AP03 — typed Metric·ID·hash

우선 후보는 versioned typed public Metric을 도입해 원 definition별 values와 primary/근거·정확한 nullable/단위를 명시하는 것이다.
generic scalar만 유지하는 대안은 primary/세부 evidence resource의 소비 경로를 모두 정의해야 한다. 현재 값 일부를 버리는 mapper는 금지한다.
public id/analysisRunId·internal metricId/definitionId의 run-bound 의미와 public resultHash·metricHash·전체 resultHash를 분리해 명명한다.
새 version은 metricHash와 Analysis resultHash를 명시적으로 구분하는 방향을 권장하되 current resultHash의 의미를 임의 재해석하지 않는다.
typed root/version·UI/SDK decoder·legacy 값·hash projection/oracle 검토 전 source Metric JSON에 Run ID를 붙이거나 해시를 다시 계산하지 않는다.

## AP04 — selection·MembershipSummary·Unit/Evidence

우선 후보는 default Unit list를 result outcomeClassifications set으로, metric 명시는 그 Metric의 unit membership set으로 정의하고
unit dedup/ordering/total·role-only 요청 의미를 명시하는 것이다. metric role filter는 명시 selection 문맥을 요구하는 방향이다.
대안인 source manifest 전체 목록은 classification 없는 unit의 outcome/Run 소속 공개 의미를 별도로 정해야 한다.
MembershipSummary의 first-page 크기·정렬/total 단위·reference 해석/접근 검증과 내부 7종→public role mapping도 함께 정한다.
[LP05](../ledger-contract-review.md)의 versioned selection/allocation bundle·hash/fan-out/legacy 전환을 같은 결정에 연결한다.
현재 요청의 optional field를 갑자기 required로 만들거나 public token/path·SUPPORTING 기본값·합성 allocation ID를 추가하지 않는다.

## AP05 — 취소 상태와 public 범위

현재 slice는 8개 public operation만 유지하고 새 cancel endpoint/Run CANCELLED 상태를 추가하지 않는 방향을 권장한다.
삭제/복합 재처리의 내부 취소/공개 차단·Compute cancel·정리 checkpoint는 필요하지만 그것이 public terminal mapping을 정하지 않는다.
대안인 사용자 명시 Run cancel은 versioned status/오류·경합/멱등/retained 결과 수명을 함께 설계한 후 별도 채택한다.
브라우저 abort를 취소 요청으로 승격하거나 Compute CANCELLED를 임의 FAILED code로 매핑하지 않는다.

## AP06 — ingress·오류·페이지·결과 availability

별도 service AND delegation·operation/read/admit scope·Member authority·owner/Guard·Core/Gateway relay profile이 필요하다.
current errors를 기준으로 invalid page/ID·owned 삭제·저장/권위 장애·503/5xx와 safe code/message/retryable·trace를 정합화한다.
Core Member 차단과 Go commit의 선형화는 별도 미확정이다. Go의 DB Tx/Guard만으로 서비스 간 권위 철회 경쟁이 해결됐다고 보지 않는다.
특히 Run list/Unit list는 410 선언 차이가 있고 GET의 400/403/5xx도 누락돼 있다. DB 장애를 404/빈 page로 축약하지 않는다.
우선 Run list 정렬 createdAt DESC + opaque ID binary ASC, bounded read/serialization·단일 응답 snapshot을 제안한다.
새 cursor/size cap·GET 413은 별도 계약 변경이다. retained Go result는 Compute TTL과 독립적으로 조회하고 실제 Go lifecycle로 접근을 판단한다.
이 후보에는 새 token/header/TTL·status/code/수치 채택이 없으며 실제 authority/HTTP·consumer/proxy·SQL/부하/운영 gate가 필요하다.

## Context 후속 리뷰 연결

[ADR-078 연결](../analysis-contract-review.md)에 같은 AP01~06의 제품 의미/대안·consumer/legacy·수용/전파를 구체화했다.
원 effective pin·failed 재접수/fence·typed read/7role/classification·direct evidence page는 미채택 후보이며 현재 schema/hash를 대체하지 않는다.
