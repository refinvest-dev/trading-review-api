# Workflow consumer·legacy 통합 판정

> **2026-11-16 wire 후속 설계:** [고정 profile·오류·원문 중계 계약](workflow-request-wire-contract.md)이 해당 상세의 현재 기준이다.
> 아래는 고정 source/과거 조사·미결 업무 범위를 포함한다. 신규 Request* schema/registry 설계 확정과 실제 runtime/consumer 수용은 구분한다.

상태: **구현 전 source/계약 리뷰**. Context [PR](https://github.com/refinvest-dev/context/pull/67)의 `80432eace1f999f907eac2a7d6481624fc92bc09`에 있는
[WCR-R01~08](https://github.com/refinvest-dev/context/blob/80432eace1f999f907eac2a7d6481624fc92bc09/docs/TRADING_REVIEW_REPROCESSING_CONSUMER_REVIEW_DRAFT.md)을 고정 연결한다.
제품 의미는 Context가 소유하며 Go는 C/Q/Result·소비자 Port·mapper/Tx·조회/Worker의 적용 조건만 정리한다.
ADR-079/WP01~04는 미채택이고 이번 변경은 Markdown뿐이다.

[OpenAPI 검토](workflow-openapi-review.md)·[통합 판정](workflow-decisions.md)·[WFP](workflow-persistence/README.md)·
[WUC](workflow/usecases.md)를 함께 읽는다. source/전파·검사/미실행 기록은 [검토 기록](../../engineering/WORKFLOW_CONSUMER_REVIEW.md)을 따른다.

## 먼저 구분할 네 상태

| 구분 | 관측/판정 |
|---|---|
| 계약 선언 | 기존 public 재처리 4개와 새 draft public/internal 4+4가 있음. 실제 mounted API/소비자 구현과 별개 |
| 조사한 구현 | Core counter/inventory 외 재처리 업무·Web caller를 찾지 못함. Go HTTP는 probe, owner query는 in-process slice |
| 실제 데이터 | 이번 DB/로그/다른 배포/외부 client inventory는 미조사. 운영 부재·legacy Reprocessing history를 가정하지 않음 |
| 활성화/수용 | source compatibility·정확 identity/receipt/profile·실제 ingress/Store/Worker와 WR/WF 수용이 필요 |

기존 API 선언을 구현 완료로 올리지 않는다. 없는 legacy Run을 전제로 migration framework를 만들거나,
source 검색 결과만으로 모든 데이터/외부 소비자 이관 gate가 닫혔다고 하지 않는다.
실제로 이관할 Account/Book/Session/Artifact/NormalizationRun/Revision·원 ID/키/시각/hash/단일 writer는 기존 인계 조건대로 확인한다.

## WCR별 Go 적용 조건

| Context 리뷰 | Go의 책임 / 다음 조건 |
|---|---|
| R01 선언/소비자 | 실제 route·handler/relay·decoder와 contract를 구분. probe/Query unit 또는 기술 Tx CI를 Workflow HTTP 수용으로 보지 않음 |
| R02 legacy 의도 | profile·원 pin/receipt가 입증된 입력만 변환. outputs/config·publish/parent NULL·key 보관/복구를 최신 설정으로 추정하지 않음 |
| R03 receipt/불명 source | WFP phase-aware AdmissionResult와 실제 Commit 결과를 구분. 확정 pin이 없으면 Domain New/Restore를 가짜 값으로 통과시키지 않음 |
| R04 Web/Core 경계 | HTTP DTO·Command/Query/Result·safe 오류를 분리. versioned mapper에 current trace·Run 참조 승인·401 중계/abort·동일 key 복구를 명시 |
| R05 parent/child pin | 부모 full binding과 child Target/InputIdentity의 별도 projection/정본 hash를 고정. 같은 필드명 때문에 hash를 공유하지 않음 |
| R06 실행 surface | raw wire 재사용은 동등성 검증 뒤 판단. local intent만으로 새 Compute field를 강제하지도, canonical/Finding/private 지원을 가정하지도 않음 |
| R07 공개/권위/삭제 | 최종 decision/ACK Outbox·current Guard·같은 Tx·actual absence 경계 유지. shared Analytics ACK와 삭제 proof를 혼동하지 않음 |
| R08 준비 판정 | 정적/소스 대조·제품 결정 대기·실행 대기를 분리. 기존 WR/WF·TR-ACC/WUC/WFP를 그대로 연결 |

## 원 receipt와 불명 source 처리

기존 Core generic idempotency row의 nullable resource_id는 새 Run의 admission receipt가 아니다.
원 profile/kind/status/code·Run mapping·full binding·확정 commit과 현재 권위를 복구할 저장 계약을 먼저 정한다.
SQL NULL/조회 miss·0/비어 있는 View를 실제 ID/미접수로 해석하지 않는다. 실제 그런 row가 존재한다고 주장하는 것도 아니다.

WP02 후보의 확정 business rejection은 callback에서 정상 outcome으로 반환해 FAILED/receipt 저장을 commit해야 한다.
실제 DML/정합성 오류는 rollback, commit UNKNOWN은 원 key/fence effect 조정이다. callback 결과만으로 recorded Run 참조를 외부에 보내지 않는다.
원 202와 원410/422의 종류를 현재 Run 상태와 분리하며 Use Case Result에 HTTP status/header를 넣지 않는다.
같은 domain 오류도 phase/현재 접근 판정에 따라 외부 의미가 다르며 구체 driver/SDK 오류는 mapper에 노출하지 않는다.

일시 저장소/registry 장애나 저장 데이터 decoding/무결성 이상은 기존 기술 오류/rollback·복구 경계다. 모든 source 오류에 business Run/profile을 추가하지 않는다.
반면 정상 legacy 형식이 새 pin 요구를 표현하지 못하는 문제를 무조건 기술 손상/일시 장애로 분류하지 않는다.
현재 후보에서 그런 source의 pin 자체를 확정할 수 없으면 새 FAILED Run의 필수 값과 recorded422를 만들 수 없는 경우가 있다.
이 gap을 fake source hash/빈 lineage·일반 Update·미기록 business422·일률503으로 해결하지 않는다.
새 source profile의 지원 범위/정확 거절 또는 명시 미확정 모델을 Context에서 정하기 전 해당 admission을 활성화하지 않는다.
Domain Restore 검증을 약화시키거나 nullable source aggregate를 선제 생성하지 않는다.

## 소비자 경계와 Port

HTTP DTO는 adapter, C/Q/Result는 실제 소비자 계약, Domain과 row/View는 각 소유 계층에 둔다.
모든 Use Case에 interface를 강제하지 않는다. 실제 필요한 작은 consumer interface/함수 주입과 모듈 공개 Facade를 사용한다.
command Aggregate Load도 Store, 순수 Query projection은 Reader다. 일반 Update/Save로 Admission/BindOnce/FinishFailure/Publication을 우회하지 않는다.

브라우저 오류 모델은 현재 code/status 외 새 trace/retryable/승인된 Run 참조를 보존할 수 있어야 한다.
Core 자기 auth401과 내부 service/delegation 거절을 분리하고 기존 auth/Strategy/Backtest/Import의 오류를 전역 변경하지 않는다.
request/response의 추가 필드·nullable·ID·생성 client round-trip과 HTTP body/duplicate decoder를 실제 검증한다.
abort/status0·JWT 만료는 durable 취소나 미접수 증거가 아니다. owner/operation/key를 보존하고 명시 취소와 결과 확인 UX를 분리한다.

Worker에 browser Context/JWT를 저장하지 않는다. 사용자 위임의 현재 authority와 내부 durable pin/claim·실행 예산을 구분한다.
Record가 owner/Guard/Generation/Tombstone 최종 권위며 Analysis는 공개 capability만 쓴다. Record→Analysis 의존을 추가하지 않는다.

## child 재사용과 정합성

부모 Target 전체에 Normalization/Analytics child의 더 좁은 Target 형식을 그대로 alias하지 않는다.
부모 original tuple/hash를 보존하고 승인된 projection으로 child input/target/create key·최초 token을 pin한다.
Normalization RFC8785 input canonicalizer를 Reprocessing logical hash로 그대로 가져오지 않는다. ownerId/ownerScope·nullable/정렬/field projection은 아직 제품 계약 조건이다.

raw child가 기존 Compute wire로 충분한지 Go local intent·source/target·키/결과·grant/ACK/삭제 binding을 함께 검증한다.
동등하면 기존 경계를 재사용할 수 있고, 의미가 달라지면 versioned protocol/수용을 먼저 정의한다. 새 purpose field나 endpoint가 무조건 필요하다고 단정하지 않는다.
canonical/terms 입력·Finding-only·private R2 export는 별도 실제 지원이 필요하다. pure 계산 함수 존재만으로 durable API 지원을 인정하지 않는다.
원 accepted Session/createdRevision·ordinary active-session unique와 기존 UUID/token/hash를 보존한다.

R2/A2는 같은 private ID/검증 incarnation·bounded stage로 준비하고, 필요한 child/lineage/pointer·parent/logical success·모듈별 disposition/ACK를 최종 단일 Tx로 공개한다.
Go ADR-0001의 Tx-bound capability를 유지하며 외부 Compute/Storage I/O는 Tx 밖이다. prepare는 PERSISTED가 아니다.
Raw-only 보존·R1/A1 유지·late result/UNKNOWN·Analytics actual absence·삭제 control/private 수명은 기존 열린 gate를 따른다.

## 다음 한 작업 단위와 종료 기준

다음은 **identity/full binding·원 admission receipt·불명 source profile 계약 상세화**다. 우선 다음을 같은 검토 범위로 묶는다.

1. owner projection·field/nullable/정렬·부모/child hash 구분과 existing identity 보존 가능성을 명시한다.
2. full binding·원 namespace/mapping·receipt 종류/보관/복구·retry successor/UNKNOWN의 정확 경계를 정한다.
3. pin 불명 source가 어느 admission 단계/오류/profile에 속할지 선택할 근거와 consumer 영향을 정리한다.
4. 필요한 vector·client/decoder·SQL/authority 수용을 기존 WR-DRAFT/TR-ACC/WFP에 연결하고 별도 채택/첫 구현 범위를 기록한다.

검토 문서 작성과 채택/구현/수용을 구분한다. 새 hash oracle·schema/enum·Store/Worker/HTTP·migration은 이번에 생성하지 않는다.
WT-T01~08·WIR/WFR·WF/WR gate를 완료 처리하지 않으며 일반적인 다음 작업 요청을 업무 구현 승인으로 확대하지 않는다.


## 순차 정책 논의 ① 연결

[Identity/hash 논의](workflow-identity-policy-review.md)·[기록](../../engineering/WORKFLOW_IDENTITY_POLICY_REVIEW.md)은 위 후속을
①~④로 나누어 첫 항목만 문서화했다. Member owner/ownerId·신규 문자열/null·일곱 필드 recipe는 미채택 후보이며
legacy 원 bytes/key/profile·기존 성공/active와 public namespace 중복 방지를 보존한다.
새 profile로 충돌을 우회하지 않으며 구현/vector·byte 호환성을 주장하지 않는다.
② request/execution binding·③ 원 admission receipt·④ 불명 source pin 거절/복구 정책은 아직 별도 논의다.
