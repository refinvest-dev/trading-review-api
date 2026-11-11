# Analysis Domain·모듈 경계 설계

상태: **구현 전 설계 후보**. 새 Go Analysis 업무 모델·Store·HTTP·Worker·DDL을 생성하지 않는다.
채택된 제품 계약과 Go 내부 설계안을 구분하며 ADR-071/073~077 DRAFT는 승인하지 않는다.

## 읽는 순서

1. [AnalysisRun·입력 identity](run-and-identities.md): Aggregate·상태·Config/pin·시계와 생성/복원.
2. [결과·Metric·selection](results-and-selection.md): 불변 결과·Metric/Finding·근거 그래프·public 차이.
3. [모듈·Lifecycle](module-and-lifecycle.md): Record/Workflow·Store/Reader·발행/삭제·ACK 소유권.
4. [Go 모델링](go-modeling.md): 값/Entity·New/Restore/validate·복사·오류·파일/package 기준.
5. [source 차이·미실행 계획](review-and-acceptance.md): AND-R01~12·AND-A01~18·후속 순서.

제품 정본은 [Domain](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/DOMAIN.md), [Analytics 계산](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS.md),
[Job protocol](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md), [Input identity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_INPUT_IDENTITY.md),
[Result integrity](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md), [Delivery](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_ANALYTICS_RESULT_DELIVERY.md),
[Persistence](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_PERSISTENCE.md)·[Lifecycle](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_DATA_LIFECYCLE.md)·
[Versioning](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_VERSIONING.md)·[public schema](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/openapi/core-api.yaml)다.
기존 문서의 업무 Core actor는 ADR-072에 따라 Go로 읽되 wire의 core* 필드·해시·enum은 유지한다.

## 모델과 소유권

| 모델 | 소유·변경 경계 | 포함하지 않는 것 |
|---|---|---|
| AnalysisRun | Analysis Aggregate Root. bounded admission/execution/publication descriptor·낙관적 version | 전체 Metric/근거 배열·Row/stream·사용자 JWT |
| AnalysisConfig·SourcePin·VersionPin | immutable VO. 정확한 Revision·두 입력·config/version/정책·실행 pin 구분 | current registry 조회·임의 default/실시간 instrument 정보 |
| AnalysisResult descriptor | Run에 귀속된 immutable 결과 모델·typed result handle. 독립 편집 Aggregate가 아님 | 대형 result 전체를 Run에 attach·COMPLETED 후 setter |
| Metric·Outcome·Observation·Relation·Membership | 불변 결과 item/entity. 해당 result/version 내 identity와 page index | 별도 CRUD Aggregate·매 item Snowflake·Go 계산 엔진 |
| Finding | 결과 item. V1 disabled rule set에서는 정확히 0개 | findingEligibility를 근거로 Go가 합성한 Finding |
| Analysis lifecycle checkpoint·ACK | Analysis 소유 실행 차단/정리·disposition/outbox. module lifecycle 기능 | 삭제 Scope Guard·Book latest pointer·Workflow Aggregate |

ReviewUnit/Allocation/canonical record/source snapshot은 TradingRecord 소유다. Analysis는 고정 Revision의 공개 contract로
사실과 완전성을 읽고 자신의 metric별 outcome/selection/role을 결합한다. Record가 Analysis membership을 해석하지 않는다.

## 이번 범위와 선행 전파

| 저장소 | 조사 기준 SHA | 의미 |
|---|---|---|
| Context | `f00d277681d18f03ce59e2013fc5bbe877ae3c30` | ADR-077 포함 정본 main. LP01~05는 계속 DRAFT |
| Go | `b266792468c21f3066d55c318f30312e07fa295f` | 선행 #45가 반영된 설계/기술 기반 |
| Core | `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1` | 입력 builder/reader 비교 source. Analysis 전체 구현으로 일반화하지 않음 |
| Compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` | Analytics Engine·protocol·projection/runtime 비교 source |
| integration | `ec40a12614a5a9f35cffaa57280c6512b93f371a` | 현재 snapshot mapping/검증 도구 기준 |

[Core snapshot #129](https://github.com/refinvest-dev/core-api/pull/129)는 Context `f00d277681d18f03ce59e2013fc5bbe877ae3c30`의 문서 전파 PR이며
조사 시 미병합·CI 성공이었다. 기존 Core main snapshot은 그 이전 pin이다. 이번 작업은 Go Markdown만 변경하며
최신 main 계약 sync·새 Go Analysis E2E 완료를 주장하지 않는다. E2E 전 snapshot/계약 sync gate는 유지한다.
정본 채택·내부 ingress/profile·실제 DB/체크포인트 인계와 명시 구현 전환은 별도다.

## 후속 Use Case·입력 준비 보완

[Analysis AUC-01~10](../analysis-usecases/README.md)에 public 8개·내부 발행 2개의 C/Q/Result·API 매핑·AP01~06 후보와
새 22개 미실행 계획을 연결했다. 대량 Artifact 준비를 HTTP 접수에 묶지 않도록 Run PENDING/Dispatch commit 뒤 Worker 준비·
Compute create 전 once-only input binding으로 우선안을 보완했다. V2 proof는 계속 Run/artifact/dispatch 이전이다.
