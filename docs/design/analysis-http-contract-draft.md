# Analysis versioned read·내부 HTTP 계약 초안 연결

상태: **ADR-078·AP01~06 미채택·업무 runtime 미구현**.
[Context PR](https://github.com/refinvest-dev/context/pull/62)·고정 commit `618c512143134a7b99c1ca700a85ffe20a800e5e`의 검토용 초안을 연결한다.
기존 public 8개·Compute 계산/input/result/hash/ACK는 유지하며 문서/CI 성공을 정책 채택이나 구현 전환으로 해석하지 않는다.

## 정본과 소비자

| 고정 Context 문서 | Go가 확인할 내용 |
|---|---|
| [HTTP 설명](https://github.com/refinvest-dev/context/blob/618c512143134a7b99c1ca700a85ffe20a800e5e/docs/TRADING_REVIEW_ANALYSIS_HTTP_DRAFT.md) | 전체 operation·req/res·인증·오류·수명·검증 한계 |
| [public read OpenAPI](https://github.com/refinvest-dev/context/blob/618c512143134a7b99c1ca700a85ffe20a800e5e/openapi/drafts/trading-review-analysis-read.yaml) | `/trading-review/v2` 9 GET·typed wrapper/selection·bounded page |
| [내부 OpenAPI](https://github.com/refinvest-dev/context/blob/618c512143134a7b99c1ca700a85ffe20a800e5e/openapi/drafts/trading-review-analysis.yaml) | `/internal/trading-review/v1` admit 1+read 9·service AND 서명 위임 |
| [checker](https://github.com/refinvest-dev/context/blob/618c512143134a7b99c1ca700a85ffe20a800e5e/scripts/verify-trading-review-analysis-draft.py) | local refs/schema/example·정확 operation/profile·위험 변이 거절 |
| [제품 gate](https://github.com/refinvest-dev/context/blob/618c512143134a7b99c1ca700a85ffe20a800e5e/docs/TRADING_REVIEW_ANALYSIS_CONTRACT_ACCEPTANCE_DRAFT.md) | AR-G01~08·16개 미실행 계획·consumer/전파·채택 조건 |
| [Go 기존 Use Case](analysis-usecases/README.md)·[계약 리뷰](analysis-contract-review.md) | AUC-01~10·AP01~06·입력 준비/발행·Reader/Store/모듈 경계 |

제품/wire 정본은 Context, Go는 Domain·C/Q/Result·작은 소비자 Port·Tx/Guard·bounded projection과 실제 SQL/이관을 소유한다.
API req/res DTO를 Application Command/Query/Result나 Domain 모델과 같은 타입으로 만들지 않는다.
아직 소비자 없는 인터페이스·DTO·adapter·빈 패키지는 생성하지 않는다.

## operation과 read 경계

현재 public `runTradingAnalysis` POST는 그대로다. 내부 `admitOwnerTradingAnalysis`는 같은 request·
`runTradingAnalysis` idempotency namespace와 202/full Run 중계를 제안하며 별도 public POST/cancel/publish는 없다.
현재 public GET 7개도 유지한다. 새 read는 다음 9개를 한 coherent view로 검토한다.

| public operationId | 내부 operationId | 반환 단위 |
|---|---|---|
| getAnalysisRunV2 | ownerGetAnalysisRunV2 | 현재 4상태 Run |
| listAnalysisRunsV2 | ownerListAnalysisRunsV2 | full Run page |
| getAnalysisReviewV2 | ownerGetAnalysisReviewV2 | Review view·Metric별 통계 |
| getAnalysisMetricV2 | ownerGetAnalysisMetricV2 | 원 typed Metric+별도 Run/hash/summary |
| listAnalysisUnitsV2 | ownerListAnalysisUnitsV2 | distinct Unit page |
| getAnalysisUnitV2 | ownerGetAnalysisUnitV2 | Record facts+nullable classification |
| listAnalysisAllocationEvidenceV2 | ownerListAnalysisAllocationEvidenceV2 | 완전 allocation bundle page |
| listAnalysisDirectEvidenceV2 | ownerListAnalysisDirectEvidenceV2 | direct record bundle page |
| listAnalysisMembershipsV2 | ownerListAnalysisMembershipsV2 | Metric membership page |

새 membership/direct 조회는 기존 summary reference와 직접 근거를 bounded 조회로 연결하는 후보다.
read `TRADING_ANALYSIS_READ_V2_DRAFT`는 Compute input/result/hash V2가 아니다. 현재 flat DTO 일부 필드만 교체하지 않는다.
Analysis가 selection/order/page를 정하고 Record 공개 contract는 bounded exact ID와 immutable facts/완전 chain을 제공한다.
Record Repository·Domain·SQL을 직접 가져오거나 조회 뒤 누락 항목 skip/total 보정으로 응답을 맞추지 않는다.

## req/res·projection 체크

- Admit는 현재 필수 Config·optional/null exact VersionSet·publishAsLatest 기본 true를 따른다. owner body·원 pin 덮기·새 namespace는 금지한다.
- Run은 PENDING/RUNNING/COMPLETED/FAILED다. Compute CANCELLED를 새 public enum이나 정상 FAILED로 임의 변환하지 않는다.
- Metric 원 typed object/metricHash를 보존하고 analysisResultHash는 wrapper에 둔다. Run ID를 원 Metric에 붙여 재hash하지 않는다.
- Review 전역 count를 sum/union/0으로 합성하지 않는다. full qualitySummary에는 같은 원 Revision의 qualityReport와 별도 capability를 함께 투영한다.
- classification null은 해당 결과 부재이며 outcome UNAVAILABLE과 다르다. 포지션 손익/0을 만들어 채우지 않는다.
- 7종 membership role·reason·selection의 Run/Revision/result/metric/order 문맥을 보존한다. role은 metric을, reason은 metric+EXCLUDED를 요구하는 새 draft 규칙이다.
- Unit/membership/allocation/direct record의 total을 구분한다. allocation 원 ID·membership IDs·전체 record/snapshot chain을 보존하며 direct 근거를 가짜 allocation으로 포장하지 않는다.
- summary는 page 0/size 20이고 membership endpoint로 같은 selection 전체를 읽는 후보다. 일반 page/size 기본 0/20·size 최대 100, offset overflow·일관 snapshot·팬아웃/메모리는 실제 저장/serializer 검증 대상이다.

## 인증·오류·수명

public은 Core Access Cookie/CSRF 경계, 내부는 ServiceCredential AND UserDelegation이다.
별도 audience `refinvest:trading-review:analysis:v1`·정확한 read/admit scope·RS256·issuer/key registry·
act.sub/caller binding을 제안한다. Import/Account-Book profile이나 외부 identity header를 권한으로 승격하지 않는다.
Member current authority→owner/Record Guard→published source/result를 확인한다. Worker도 실행/발행 시 현재 권위를 확인한다.
traceparent/tracestate는 선택 header이고 인증 근거가 아니다. 응답 no-store·public Cookie/internal auth Vary 후보를 실제 relay/cache에서 검증해야 한다.

400/401/403/404/409/410/422/500/503·safe ErrorResponse code/message/status는 미채택이다.
내부 인증 실패를 브라우저 logout으로 변환하지 않으며 current public POST 오류 중계는 별도 compatibility gate다.
503 retryable은 same-key 결과 복구/승인 정책이며 새 key로 중복 접수하는 허가가 아니다. driver/SDK/원문 값은 공개 메시지로 전파하지 않는다.

V2 proof는 Run/artifact/dispatch 이전이다. 이후 짧은 durable PENDING/Dispatch·Worker preparation·Compute create 전
두 artifact의 once-only full binding을 유지한다. 준비 예산과 Compute Job 생성부터 24h cutoff를 혼동하지 않는다.
요청 context의 timeout/브라우저 abort는 접수된 작업 취소가 아니다. 장기 deadline/cleanup 예산은 별도 채택 조건이다.
일반 발행은 Analysis Tx, R2/A2는 Workflow의 동일 실제 Tx·current Guard·sealed receipt를 따른다.
prepare는 PERSISTED ACK가 아니며 모듈 ACK Outbox는 결정 commit 후 전송한다. local FAILED/취소만으로 새 stale ACK 사유를 만들지 않는다.
Raw-only는 기존 Ledger/Analysis를 보존한다. 취소 접수·TTL만으로 purge 완료를 선언하지 않는다.

## 검증 증거와 적용 순서

Context checker는 19 operation·199 req/res 예제·정상 query 3건·위험 변이 60건 거절을 확인했다.
기존 정본/다른 draft/문서/impact를 포함한 11개 명령도 로컬에서 성공했다. 원 Metric/golden hash equality와
별도 synthetic Normalization evidence의 schema/ID 연결 검사이며 하나의 실제 joined pipeline fixture가 아니다.
실제 JWT/authority·SQL/lock·hash 재계산·financial 의미·masking registry·전체 provenance·부하/E2E는 이 checker가 증명하지 않는다.
새 YAML 중복 key는 모두 거절한다. 원정본의 동일 값/설명 annotation만 호환한 것은 기존 canonical lint 전체 정리 완료가 아니다.
AR-G01~08·16개 제품 계획과 기존 Go AND/AUC/LUC 계획은 미실행이다.

[integration #59](https://github.com/refinvest-dev/integration/pull/59)는 두 YAML의 exact mapping과 실제 PowerShell 선행 gate를 준비한다.
[Core #129](https://github.com/refinvest-dev/core-api/pull/129)는 조사 당시 미병합으로 기본 integration sync/smoke가 문서 누락에서 실패했다.
[고정 후보 sync](https://github.com/refinvest-dev/integration/actions/runs/42994840067)는 이전 Context main과 Core #129 head·integration #59 head 조합의 성공이다.
artifact의 다섯 SHA/clean을 확인했으며 새 Analysis YAML이나 Go 업무 E2E의 성공 증거로 승계하지 않는다.

반영 순서는 Core #129→integration #59→Context 새 초안→새 Core snapshot/refs·docs marker 검토→최신 main sync다.
Context preview는 integration main의 분류를 사용하므로 #59 전에는 새 YAML 미분류로 실패한다. 검사 우회나 E2E 선행 진행은 하지 않는다.
Go는 위 고정 Context 링크를 읽으며 snapshot/revision 자동 동기화 체계가 이미 있다는 뜻이 아니다.
Core 기존 TradingReview writer/Worker 중단·같은 PostgreSQL의 TR만 인계·실제 ID/checkpoint/복구는 운영 적용의 별도 gate다.
초안 PR merge도 profile/code·신규 view 활성화와 다르다. 후속은 이 초안의 consumer 리뷰와 Analysis 저장/Tx 설계다.
새 Store/HTTP/Worker/DDL은 명시 구현 전환 후 확정 범위에서 진행한다.


## 후속 저장·트랜잭션 설계

[Analysis 저장 설계](analysis-storage/README.md)에 소비자 Reader/Store·durable 접수/입력 pair 고정·Tx/lock/CAS·
UNKNOWN·sealed stage/일반·복합 공개/ACK·현재 Guard/read snapshot과 source 대조·미실행 계획을 연결했다.
위 선행 PR 상태와 후보 sync는 당시 기록이다. 저장 설계 조사에서는 Core #130·integration #60·Context #63·Go #50의 merge를 확인했지만,
그 사실만으로 새 Go 업무 E2E·최신 main 동기화·정책 채택을 완료한 것은 아니다. 다음은 Analysis Worker 실행 명세다.
