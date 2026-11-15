# request descriptor·원 decision 필드

상태: **ADR-080/081 내의 구현 전 Go 저장 기술 우선안**. public req/res를 추가하거나 DRAFT wire를 활성화하지 않는다.
정본은 [admission 계약](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_ADMISSION_CONTRACT_DRAFT.md)·[public YAML](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/openapi/drafts/trading-review-reprocessing-public.yaml)이다.
아래 경로는 저장 의미를 식별하는 문서상 이름이다. 실제 column/Go struct·새 public JSON 이름으로 고정하지 않는다.

## namespace와 request intent

| 자료/원 필드 | live 원장에 보존할 의미 | 같은 key 비교 |
|---|---|---|
| owner/operation/key | 검증 Member owner의 기존 namespace·key의 정확 identity. 보호 표현은 [key 설계](key-and-control-protection.md) | owner+operation+key. Book/profile을 namespace에 추가하지 않음 |
| requestProfile / storageCodec | 원 입력 계약과 별도 내부 codec 식별·비교 규칙 버전 | 원 profile 기준. 저장 codec 이동으로 원 profile을 최신화하지 않음 |
| path.tradingBookId | 정확 Book typed opaque ID | hash가 같거나 latest인 다른 Book으로 대체 금지 |
| sourceLedgerRevisionId | 정확 source ID | 같은 content hash의 다른 source ID도 다름 |
| sourceAnalysisRunId | exact ID 또는 None | 이 V2 DRAFT에서 omitted/null은 None. supplied ID는 같아야 함 |
| reprocessingType | 기존 다섯 enum의 정확 값 | type 변경은 다름 |
| requestedOutputs | LEDGER_ONLY / LEDGER_AND_ANALYSIS / ANALYSIS_ONLY | 정확 일치. target component를 보고 추론하지 않음 |
| targetVersionSet | 아래 full component 문서·각 presence·원 versionSetHash | 사용 child의 좁은 hash만 비교하지 않음 |
| reasonCode | 원 요청의 허용 reason/운영 actor 근거 ref | 같은 key의 reason 변경은 conflict. cross-key 수렴은 권한/감사 별도 |
| analysisConfig | Analysis 포함 시 아래 완전 Config·허용된 원 값/표현 | LEDGER_ONLY에서는 없는 값. source/current default로 채우지 않음 |
| publishAsLatest | 원 profile의 effective boolean | omitted/true는 true, false는 다름. null 거절 |
| retryOfReprocessingRunId | 생략한 None 또는 명시 exact FAILED parent ID | null 거절. parent 변경은 다름. 자격/chain/effect/단일 successor 별도 검증 |

object key 순서는 의미 차이가 아니다. duplicate/금지된 null/추가 top-level key/coercion을 비교 이전 decoder가 거절한다.
opaque source/Run ID를 Member subject의 decimal 규칙으로 변환하지 않는다. 큰 ID/정확 숫자를 float64로 왕복하지 않는다.
public/internal relay 경로가 달라도 operation class는 기존 `requestTradingReprocessing`을 사용한다. cancel namespace로 receipt를 이동시키지 않는다.
requestProfile은 request 의미의 버전이며 service/위임 인증 profile·Core/Gateway 경로와 별개다. 같은 V2 의미를 public/internal로 중계했다는 이유만으로 다른 요청으로 만들지 않는다.
실제 서로 다른 request 의미 버전은 검증된 명시 mapping이 있을 때만 동등하게 비교한다. profile을 unique namespace에 넣어 충돌을 피하지 않는다.

## full Target의 저장 경로

| component | 보존할 원 필드 |
|---|---|
| Target | versionSetHash, normalizer/reconstruction/analytics 각각의 omitted / explicit null / value 상태 |
| normalizer | sourceDialectVersionsByArtifactRole.TRADE_HISTORY·POSITION_HISTORY, adapterVersion, normalizerVersion, canonicalSchemaVersion, implementationDigest, versionSetHash |
| reconstruction | instrumentTermsVersionByInstrument의 모든 exact key/value, reconstructionPolicyVersion, reconciliationVersion, reviewUnitSchemaVersion, evidenceSchemaVersion, implementationDigest, versionSetHash |
| analytics | metricDefinitionVersionsByMetricId의 전체 허용 map, findingRuleSetVersion, analysisConfigVersion, evidenceSchemaVersion, implementationDigest, versionSetHash |

Metric map의 현재 세 필수 key는 ENTRY_WITHIN_WINDOW_AFTER_LOSS·INITIAL_EXPOSURE_CHANGE_AFTER_LOSS·WIN_LOSS_HOLDING_DURATION_DIFFERENCE다.
부모 full Target과 각 child projection/hash를 구분한다. 미사용 component도 원 요청에 있으면 보존하고 omitted/null을 임의 합치지 않는다.
VersionSet의 opaque version/implementationDigest를 trim/case-fold하거나 최신 registry로 resolve해 원 descriptor를 바꾸지 않는다.
순서 없는 map의 key 순서는 비교에 영향이 없지만 key 자체·값은 중요하다. 배열은 정본이 순서를 정한 경우에만 그 규칙을 따른다.

## AnalysisConfig V1의 최소 완전 문서

| 경로 | 보존 규칙 |
|---|---|
| schemaVersion | 원1. 향후 decoder 지원과 원 계약의 버전을 구분 |
| analysisPeriod.startInclusive / endExclusive | 원 profile/VO의 정확 시점·정밀도/구간 의미. 승인되지 않은 시간/문자열 보정 금지 |
| reviewTimezone / timezoneDatabaseVersion | 원 zone 이름과 pinned catalog 버전. 서버 timezone/default로 대체 금지 |
| outcomeBasis / fundingTreatment | NET_TRADING_PNL / EXCLUDED의 원 계약 값 |
| eligibleReviewUnitPolicy / reversalTreatment | COMPLETE_AND_RECONCILED_ONLY / SEPARATE |
| reentryWindow / baselinePolicy | PT30M / PRIOR_PERIOD_SAME_INSTRUMENT_DIRECTION |
| metricMinimums | reentryEligibleLosses, exposurePairs, priorBaselineEpisodes, holdingWins, holdingLosses의 정확 integer |
| findingMinimums | reentryEligibleLosses, exposurePairs, holdingWins, holdingLosses의 정확 integer |

위 기본 정책 값은 현재 V1 정본을 식별하는 것이며 생략된 Config를 채우는 default가 아니다.
Config 원 문서와 검증된 analysisConfigHash를 구분한다. [canonical 계산 정본](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_ANALYTICS.md)의 해시 규칙을 저장 codec의 JSON 정렬 규칙으로 교체하지 않는다.
current schema의 nested extension 허용과 시간/값 동등성의 적용 범위는 [codec·legacy](legacy-and-codec.md)를 함께 따른다.

## verified facts와 원 decision

| 내부 역할 | live 원장의 필수 의미 |
|---|---|
| admitted facts | 실제 source ID/incarnation·원 source profile·필요 source/target/config hash·검증 provenance·원 실행 binding/Run decision ref |
| request audit | 요청별 reason·접수/decision 시각·허용 actor/권한 판정의 최소 ref. 원 Run.reason/부모 mapping은 불변 |
| accepted decision | 원 admission 종류·정확 Run 참조·원 decision 시각. 현재FAILED여도 원202 의미 |
| recorded rejection | 원 profile/code·정확 FAILED Run 참조·원 failure/admission witness. 원410/422 의미 유지 |
| No-Run rejection | 원 profile·REPROCESSING_SOURCE_PIN_UNAVAILABLE·확정 부족 witness·원 decision 시각. Run/attempt/Dispatch/logical key 없음 |
| technical/UNKNOWN | 정상 durable business decision의 한 종류로 저장하지 않음. 원 operation/fence 복구 자료와 구분 |

같은 Run으로 수렴한 다른 key도 자기 intent/audit/원 decision을 가진다. 현재 Run state로 과거 admission 종류를 복원하지 않는다.
영속 decision은 commit 확인 뒤에만 반환하며 HTTP status/header/message/trace bytes 자체를 Domain에 고정하지 않는다.
storage decoder/Restore는 accepted·recorded·No-Run 조합을 검증한다. No-Run에 RunID/완전 pin을 넣거나 recorded code에서 RunID를 빼면 저장 정합성 오류다.
정확 필수 witness는 [다음 문서](witness-and-diagnostics.md)를 따른다. crypto envelope/descriptor digest는 logical root·Compute input/result hash에 편입하지 않는다.
