# 필수 판정 근거와 추가 진단

정본 [수명 정책](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_RECEIPT_RETENTION.md)의 원장/진단 분리를 필드 단위로 구체화한다.
필수 witness는 원 admission 종류·동일 요청 비교·요청별 감사·정상 부족 판정을 검증할 최소 근거다. 원 거래/계산 결과 전체를 보관하는 감사 창고가 아니다.

## 필수 witness의 공통 항목

| 경로/역할 | 최소 자료 | 재사용/삭제 규칙 |
|---|---|---|
| witnessProfile | 판정 규칙/profile·source schema/producer 버전 | 당시 적용 의미가 확인돼야 함. 최신 default로 재판정 금지 |
| sourceBinding | exact source ID·incarnation/변경 검출 ref·Book/scope 결속 | client 주장/동일 hash의 다른 source로 바꾸지 않음 |
| authorityObservation | 실제 권위 read의 검증 identity·최소 snapshot/version 또는 불변 증거 ref·관측 시점 | 임의 string/시각만으로 정상 legacy/commit 선형화를 증명하지 않음 |
| requiredPinAssessment | 이 type/outputs/profile에 필요한 pin 역할과 각각 확인된 값/정상 부족의 판정 | 원 sourceDeletionGeneration과 현재 삭제 generation 구분 |
| decisionEvidence | 원 결정과 근거의 결속·validator/profile·결정 시각 | receipt/control incarnation·원 decision 참조와 함께 검증 |
| auditBinding | 원 요청별 reason·검증 actor 종류/최소 권위 ref·명시 parent와 자격 판정 ref(있을 때) | service/JWT/credential 원문 저장 금지. 운영 reason만으로 권한 인정 금지 |

자료는 self-contained bounded snapshot 또는 동일 수명의 검증 가능한 durable ref로 보존한다. ref만 남기고 대상 witness가30일 뒤 사라지면 안 된다.
business source가 삭제되면 관련 원장/witness도 삭제 우선이다. 원장 보존을 위해 source/개인 자료의 삭제를 거절하거나 복구하지 않는다.
원장 조회는 현재 authority/Guard를 통과해야 한다. 과거 권한 witness는 현재 접근 권위가 아니다.

## outcome별 근거

| outcome | 필수 근거 | 진단 또는 금지 자료 |
|---|---|---|
| 새 정상 접수 | 완전 검증된 exact source/target/config·실행 binding·원 Run/Dispatch admission ref | Compute response body·현재 registry dump 전체는 필수 아님 |
| 다른 key의 실행 수렴 | 정확 같은 execution·검증된 원 admission 종류·원 Run/decision ref·새 요청 audit | currentFAILED만 보고 원 code 추정 금지 |
| recorded business rejection | full pin과 원 code를 정당화한 최소 compatibility/지원/config/source availability 판정·FAILED Run/admission ref | 일시 registry/DB timeout을 VERSION_UNAVAILABLE 같은 business failure로 변환 금지 |
| No-Run | 아래 정상 legacy 부족 증거, 원 descriptor/profile·code/시각/audit | 가짜 hash/Run·누락 pin을 최신 source/default로 채우기 금지 |

RecordedFailure의 source unavailable410와 기존422 code 집합을 [admission 계약](https://github.com/refinvest-dev/context/blob/0f089d1a317466e8df635e6a48eb5b0ff7d593d6/docs/TRADING_REVIEW_REPROCESSING_ADMISSION_CONTRACT_DRAFT.md)대로 유지한다.
모든 failure에 새 원격 witness 계약이 이미 있다고 주장하지 않는다. 해당 producer의 권위/원자 결속을 확인하지 못하면 관련 profile 활성화 gate다.

### No-Run의 정상 부족 증거

기술 우선안의 최소 검증 묶음은 다음과 같다. 내부 역할 이름이며 새 public enum·오류 details가 아니다.

1. 접근 가능한 exact source와 변경 검출 incarnation을 고정한다.
2. source의 원 producer/schema/profile이 정상 legacy 범주라는 권위 근거를 확보한다. row에 값이 NULL이라는 사실만으로 충분하지 않다.
3. 요청 type/outputs가 요구한 pin 역할과 그 profile이 원래 제공하지 않는 역할을 대조한다. 확인한 사실만 저장하고 완전 실행 binding으로 승격하지 않는다.
4. 당시 read/증거의 무결성과 현재 Guard를 같은 실제 admission Tx에 결속한다. 외부 증거를 읽었다면 DB 재검증/version 결속이 필요하다.
5. 원 descriptor·부족 witness·decision/mapping을 함께 commit한다. 기존 receipt UNKNOWN·damaged profile·일시 읽기 실패와 구분한다.

필수 증거가 원 producer에 없으면 No-Run을 구현할 준비가 된 것이 아니다. 로그/추측·‘오래된 row’·빈 hash를 evidence로 삼지 않는다.
No-Run 뒤 근거가 확보돼도 같은 key는 원 거절을 replay한다. 승인된 복구 뒤 새 key의 정상 admission으로만 실행하며 FAILED retry parent가 아니다.

## 추가 진단 allowlist

| 자료 | 저장 허용 범위/목적 |
|---|---|
| phase별 기술 관측 | 안전한 phase 분류·시도 번호·소요/대기 시간·내부 관측 시각 |
| validator 보조 결과 | 필수 witness에 속하지 않는 안전한 check 분류/집계. source value/거래 row 미포함 |
| dependency 보조 상태 | allowlist된 의존성 종류/오류 class·안전한 관측 ref. response body/host/URL/token 미포함 |
| 조사 correlation | 필요한 경우 내부 접근 제한 correlation ref. 현재 HTTP trace를 원 receipt의 필수 identity로 고정하지 않음 |

이 자료도 추가 저장이 항상 필수라는 뜻은 아니다. 사용 목적·민감도·크기 상한이 확인된 필드만 두며 최초 decision+P30D 이전에도 명시 삭제가 우선이다.
raw CSV/전체 body·SQL 원문/stack local 값·credential/JWT/Compute token·locator/filename·거래/Metric/Finding 결과 전체는 기본 allowlist에서 제외한다.
normal Reader/공개 오류에는 진단을 포함하지 않는다. safe code/message/현재 trace는 inbound에서 구성한다.

## 30일 정리의 검증 기준

진단이 없거나30일 정리된 상태에서도 같은 key의 동일 요청 비교·원202/기록410/422/No-Run projection·reason/parent audit가 가능해야 한다.
가능하지 않다면 필요한 필드를 필수 원장으로 옮기고 기존 자료의 검증된 이관을 설계한다. 이미 잃은 근거를 새 값으로 생성하지 않는다.
원장/witness 손상·decrypt/codec 불능은 저장/기술 오류이며 새 요청 허가나 No-Run fallback이 아니다.
삭제 전환 후 최소 차단에는 descriptor·witness·reason/parent·Run 참조를 남기지 않는다. 허용 control 최소 증거와 원 admission payload를 구분한다.
cleanup의 실제 부재는 [실행 설계](cleanup-and-recovery.md)를 따른다. 이 문서는 실제 정리/보안 수용의 증거가 아니다.
