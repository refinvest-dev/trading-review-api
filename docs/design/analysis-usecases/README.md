# Analysis Use Case·API 매핑 카드

상태: **구현 전 설계·미채택 계약 후보 포함**. 업무 코드·타입/Port·HTTP/Worker·SQL/DDL·새 OpenAPI는 생성하지 않는다.
[Domain 카드](../analysis-domain/README.md)와 정본을 바탕으로 public 8개와 내부 발행 2개를 구체화한다.
카드가 곧 10개 interface/package/endpoint를 뜻하지 않는다. 작은 소비자 interface·함수 주입을 허용한다.

## 카드와 읽는 순서

| ID | Use Case/능력 | 입력→결과 | caller/소유 |
|---|---|---|---|
| AUC-01 | RunTradingAnalysis | RunTradingAnalysisCommand→AnalysisAdmissionResult | Core 중계·Analysis command |
| AUC-02 | PollTradingAnalysisStatus | GetAnalysisRunQuery→AnalysisRunResult | public HTTP·Analysis Query |
| AUC-03 | ListTradingAnalysisRuns | ListAnalysisRunsQuery→AnalysisRunPageResult | public HTTP·Analysis Query |
| AUC-04 | GetTradingReview | GetTradingReviewQuery→TradingReviewResult | public HTTP·Analysis Query |
| AUC-05 | GetBehaviorMetric | GetBehaviorMetricQuery→BehaviorMetricResult | public HTTP·Analysis Query |
| AUC-06 | ListReviewUnits | ListReviewUnitsQuery→ReviewUnitPageResult | public HTTP·Analysis selection + Record read |
| AUC-07 | GetReviewUnit | GetReviewUnitQuery→ReviewUnitResult | public HTTP·Analysis + Record read |
| AUC-08 | GetReviewUnitEvidence | GetReviewUnitEvidenceQuery→ReviewUnitEvidencePageResult | public HTTP·Analysis context + Record chain |
| AUC-09 | PublishAnalyticsResult | PublishAnalyticsResultCommand→AnalysisPublicationReceipt | Worker·Analysis Tx owner |
| AUC-10 | PublishPreparedAnalysis | PublishPreparedAnalysisCommand→PreparedAnalysisReceipt | Workflow 최종 Tx의 Analysis 참여자 |

1. [접수](admission.md): HTTP admission과 durable 입력 준비·원 key/once-only binding.
2. [상태/Review 조회](status-and-review.md): 로컬 상태·목록·완전 Review와 결과 수명.
3. [Metric/Unit/Evidence](metrics-and-evidence.md): result-bound selection·정확한 Ledger batch.
4. [내부 발행](publication.md): stage/검증·일반/복합 Tx·ACK/취소.
5. [API 매핑/후보](api-mapping.md): 현재 8개 operation·req/res/오류·AP01~06.
6. [source/미실행 계획](review-and-acceptance.md): AUC-R01~12·AUC-A01~22·다음 단계.

## 공통 경계

HTTP req/res→검증한 actor/owner scope와 Command/Query→Application Result→승인한 public DTO로 변환한다.
ctx는 취소/deadline/trace 수명이다. cookie/JWT·http.Request·pgx.Tx·Domain Aggregate/Row를 C/Q/Result에 넣지 않는다.
Result는 성공 의미·값·admission/publication receipt이며 HTTP status/header나 오류를 담지 않는다.
정상 Query가 Compute poll/Artifact 생성/grant 갱신/새 Run 접수를 수행하지 않는다.
service 인증 AND 서명 사용자 위임·현재 Member authority·Account/Book owner/Guard가 필요하다.
채택·운영 구현된 Analysis ingress audience/path/scope registry는 아직 없다. 후속 [Analysis HTTP DRAFT](../analysis-http-contract-draft.md)는
별도 profile 후보를 정의하지만 미채택이며 ADR-074~076 profile를 자동 확대하지 않는다.
Worker는 사용자 JWT 대신 durable owner/source/pins·현재 Guard와 claim/attempt fence를 확인한다.

foreign/absent는 존재를 숨기고 owned 삭제/미공개 상태·dependency/저장 이상은 구분한다.
요청 timeout/브라우저 abort는 이미 commit한 Run을 취소하지 않는다. 장기 작업 수명·명시 취소·purge 완료는 별도다.
Raw-only는 retained Ledger/Analysis를 보존하고 Book 전체 삭제와 다르게 취급한다.

## 기준과 검증 범위

- Context `f00d277681d18f03ce59e2013fc5bbe877ae3c30`: [API](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_API.md), [public schema](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/openapi/core-api.yaml),
  [protocol](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md), [identity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md),
  [integrity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md), [delivery](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md).
- Go `e7d8e8d9bf4d3d4d6f992ad2f435130b79d19a40`: 선행 #46의 Analysis Domain. Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`·Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`는 비교 source다.
- [Core snapshot #129](https://github.com/refinvest-dev/core-api/pull/129)는 조사 시 미병합이다.
  이전 Import main 증적은 해당 SHA에 한정하며 현재 최신 sync/Analysis E2E로 승계하지 않는다.
- 접수 전 두 Artifact 준비를 우선 제안한 Domain 초안을 이번 카드에서 **짧은 durable admission 뒤 Worker 준비**로 보완했다.
  V2 eligibility는 계속 Run/artifact/dispatch 이전이고 전체 Compute input binding은 create 이전 한 번 고정한다.
  public PENDING/QUEUED를 유지하며 PREPARING 같은 새 public enum을 추가하지 않는다.
- AP01~06은 Context 후속 리뷰 전 미채택이다. ADR-071/073~077·LP01~05도 승인하지 않는다.
  새 22개 수용 계획은 미실행이며 문서/기술 CI가 구현·정책·운영 인계 완료를 뜻하지 않는다.
