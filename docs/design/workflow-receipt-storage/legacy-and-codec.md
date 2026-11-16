# 저장 codec·legacy·크기 경계

상태: 구현 전 Go 기술 우선안. [descriptor](descriptor-and-decision.md)·[witness](witness-and-diagnostics.md)·
[key/control](key-and-control-protection.md)을 실제 adapter에 연결하기 전 검증 기준이다. 새 wire serializer·hash/profile·migration 코드를 추가하지 않는다.

## 내부 codec과 Go 계층

| 계층 | 책임 |
|---|---|
| inbound | 원 profile의 strict req DTO·presence/null·body budget·검증 principal. API req/res는 별도 |
| application/contract | typed intent와 확인 facts·결정/오류·작은 Tx-bound 소비 능력. storage JSON/crypto SDK 없음 |
| domain | 업무 불변식·decision 조합 검증·New/Restore/private validate·복사 snapshot. DB/암호화/현재 default 조회 없음 |
| persistence/crypto adapter | versioned 저장 envelope·bounded lossless codec·암호 검증·현재 row/incarnation CAS |
| composition/platform | key provider/clock/실제 Tx binding·종료. 제품 비교 의미의 소유자가 아님 |

입력 requestProfile·저장 codec version·crypto profile은 서로 다른 축이다. storage codec을 바꿔도 원 request 의미/원 decision은 유지한다.
저장 codec 후보는 명시 version envelope와 typed known fields·필요한 presence/extension을 담는 제한된 document다. SQL row/Domain을 그대로 JSON marshal하지 않는다.
unknown 저장 codec/enum·필수 누락/모순·정수 overflow·crypto 인증 실패는 명시 오류다. 새 요청/legacy 부족/기존 receipt 없음으로 바꾸지 않는다.
API DTO를 그때그때 다시 marshal해 receipt를 복구하거나 map[string]any/float64로 큰 ID/정확 숫자를 읽지 않는다.
`omitempty`로 false/유효0/빈 집합·explicit null을 잃지 않는다. 반환 Snapshot의 map/slice/RawMessage는 복사해 내부 alias를 노출하지 않는다.
필요한 presence 타입은 해당 decoder/모듈의 작은 타입으로 두며 모든 계층 공통 BaseReceipt/Option/UseCase interface를 강제하지 않는다.

## profile별 presence·동등성

| 경우 | 저장/비교 |
|---|---|
| sourceAnalysisRunId omitted vs null | 이 V2 DRAFT에만 None으로 동등. 원 다른 profile은 명시 mapping 전까지 보존 |
| publishAsLatest omitted vs true | 이 V2의 effective true. false 유지, null 거절 |
| retry parent omitted vs null | omitted는 None, null은 현재 DRAFT가 거절. input을 자동 repair하지 않음 |
| 미사용 Target component omitted/null/value | 원 상태와 문서 보존. 임의 동등화/잘라내기 금지 |
| object key 순서 | 의미 차이 아님. 정확 key/value·허용 presence는 보존 |
| Decimal/큰 integer/시각 | 정본 VO/profile의 허용 동등성만 사용. float·일괄 scale 제거·timestamp truncate 금지 |

문서화되지 않은 값 동등성은 임의로 추가하지 않는다. 저장 표현을 lossless하게 유지하고 해당 profile의 비교 함수/벡터를 구현 전에 검증한다.
특히 timestamp 문자열의 다른 offset/정밀도·허용 extension의 의미가 wire schema만으로 정해졌다고 하지 않는다.
의미를 확정할 근거가 부족한 profile은 활성화 gate이며 이미 접수된 원장을 최신 규칙으로 비교해 덮지 않는다.

## nested extension의 source gap

현재 AnalysisConfig 최상위는 closed지만 AnalysisPeriod·MetricMinimums·FindingMinimums 등 nested schema는 `additionalProperties: false`가 명시되지 않은 곳이 있다.
AnalyticsVersionSet/metric map도 전체 구조가 모두 closed라는 가정은 할 수 없다. [기준 YAML](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/openapi/core-api.yaml)을 그대로 확인한다.
따라서 Go가 알려진 필드만 decode해 추가 값을 버리거나, 기존 schema가 허용한 nested 값을 새400으로 거절하는 동작을 독자 도입하지 않는다.
기술 우선안은 schema가 허용한 nested extension의 이름·정확 JSON 값/숫자 표현·presence를 제한된 lossless 보조 문서로 보존하는 것이다. 원 HTTP body 전체를 저장하는 방식은 아니다.
extension의 실행/해시/동등성 의미가 정본에 없으면 canonical 입력으로 임의 해석하지 않는다. 관련 producer/consumer와 Context에서 의미/허용 범위를 확정한 뒤 그 profile을 활성화한다.
이번 작업은 Context schema를 닫거나 extension hash 규칙을 만들지 않는다. 저장에서 보존할 수 있다는 것과 실행 가능하다는 것은 다르다.

## 크기/카디널리티와 자료 배치

| 자료 | 현재 근거/처리 |
|---|---|
| public transport key | 기존 ASCII1~128. 이를 확대/축소하거나 임의 trim하지 않음 |
| 원 request/Target/Config | 일부 string/map에 maxLength/maxProperties가 없어 원 schema만으로 정확한 전체 byte 상한을 계산할 수 없음 |
| 필수 witness | 원 판정을 검증하는 최소 bounded 자료 또는 동수명 durable ref. 거래/결과 전체는 제외 |
| 추가 진단 | allowlist·필드 크기/batch 상한을 설정하고 삭제/30일 정리 가능하게 분리 |
| legacy payload | 원 profile/encoding·길이/coverage를 inventory로 확인. 최신 상한에 맞춰 자르거나 digest로 치환 금지 |

[ADR-082](../workflow-request-profile.md)의 신규 HTTP/body·map cardinality 상한은 채택됐다. 정확 wire/registry·실제 caller/legacy 검증은 적용 전에 닫고 저장/암호화 plaintext 상한은 envelope/witness·inventory와 별도 대조한다.
Go 내부 임의 수치를 wire의 새 validation 계약으로 단정하지 않는다. 원 값을 truncate/JSON 일부만 저장/해시만 남기는 방식으로 lossless 비교를 깨지 않는다.
bounded decode·streaming/분할 저장이 필요하면 admission Tx 안에서 완성 참조/version을 원자 결속하며 외부 Object I/O는 Tx 밖이다.
동수명 witness 저장소는 정상 Query endpoint가 아니고 private/권한/삭제/실제 부재 계약에 참여해야 한다. 새 Object 저장 도입은 실제 소비·수명 검증 뒤다.

## legacy 이관 판정표

| 기존 자료 | 처리 |
|---|---|
| 완전 descriptor/decision/profile·참조/원 clock 확인 가능 | 검증된 동등 mapping으로 이관. 원 key/ID/token/hash·decision/audit 유지 |
| opaque fingerprint와 resource ID만 있음 | 그 값만으로 reason/outputs/parent·원202/기록실패·No-Run을 복원할 수 없음. 원 witness/producer 기록 대조가 필요 |
| resource_id NULL/SQL getLong0 | 미완성 claim/데이터 결손/UNKNOWN 구분. ID0/정상 replay/새 요청 허가로 바꾸지 않음 |
| source pin이 정상 legacy profile에서 부족 | 독립 권위 증거로 확인한 새 admission만 No-Run 자격. 기존 receipt를 소급 No-Run으로 교체 금지 |
| 원 descriptor/decision/시각 불명 | 최신 source/현재FAILED·현재시각으로 생성 금지. 해당 mapping의 복구/검증 또는 인계 중단 사유 |
| 보호 key/capsule/crypto profile 미지원 | 승인된 정비/복구 절차로만 이동. read 시 새 tag/빈 key·새 incarnation 자동 생성 금지 |

[Core 기존 adapter](https://github.com/refinvest-dev/core-api/blob/c450aeb331bdc90d5cb1cdca5a2638012a1f7d91/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt)는 fingerprint/resource_id와 평문 key 기반이다.
이는 새 원 descriptor/witness/key 보호·정당한180일 해제가 이미 구현됐다는 증거가 아니다. 실제 재처리 이력이 없다고 가정하지 않고 원 inventory/DB history를 확인한다.
이관은 일반 Query의 repair가 아니다. Core TR writer 중단·history/checksum·backup restore·단일 writer 수용과 함께 명시된 범위에서 진행한다.

## 미실행 수용 연결

WFP-P03/P11/P12·WR-DRAFT-03~09에는 presence/동등성·원 decision·extension 보존/미지원·원 codec/legacy 실패 사례를 연결한다.
WFP-P06~09·TR-ACC-DELETE/WF-G08에는30일 진단 정리 뒤 replay/witness 보존·root purge control·crypto 회전/복원·삭제 원자성을 연결한다.
지원 codec별 round-trip/equality golden 사례·exact nested schema field coverage·key framing/회전 collision·bounded heap·실제 SQL/HTTP/이관/복원 수용은 아직 실행하지 않았다.
문서/정적 필드 대조는 이 assertion의 성공이 아니다. 정확 물리 제약/SQL과 검증 구현은 다음 단계다.

## Context 후보와 저장 구조 후속

[계약 경계](contract-boundaries.md)에 ADR-082의 채택된 closed nested·canonical UTC 입력·byte/depth/cardinality·압축 미지원/400·413·415를 연결한다. 기존/legacy extension은 보존하고 정확 wire/consumer·실제 검증 전 current API에 새 제한을 먼저 적용하지 않는다.
[물리 모델](physical-model.md)·[SQL/잠금](sql-and-lock-plan.md)은 lossless 암호화 document와 최소 lookup/control을 분리한다.
문서상 bytea/타입 후보가 wire 한도·암호화 overhead·legacy inventory를 검증한 것은 아니다. 원 profile/clock/decision 손상을 새로운 기본값으로 보정하지 않는다.
