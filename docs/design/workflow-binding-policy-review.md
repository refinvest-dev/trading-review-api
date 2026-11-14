# Workflow request/execution binding 논의 연결

> **2026-11-15 채택 후속:** [현재 채택 정책](workflow-policy-decisions.md)·[기록](../../engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)이 우선한다.
> 아래는 채택 전 검토/당시 source·미확정 상세다. 과거 미채택 표기로 이번 명시 채택을 취소하지 않는다.
> exact 계약·수명/삭제·profile/legacy는 관련 구현 전 문서 설계로 확정하며 새 업무 구현/활성화는 별도다.

## 채택 전 검토와 남은 상세


상태: **② 미채택 후보 연결**, Context [PR](https://github.com/refinvest-dev/context/pull/69) `e5267d1512ba24484d8e48763553cd445422e3ce` 기준.
[제품 후보](https://github.com/refinvest-dev/context/blob/e5267d1512ba24484d8e48763553cd445422e3ce/docs/TRADING_REVIEW_REPROCESSING_BINDING_POLICY_DRAFT.md)와
[① 권고 범위](https://github.com/refinvest-dev/context/blob/e5267d1512ba24484d8e48763553cd445422e3ce/docs/TRADING_REVIEW_REPROCESSING_IDENTITY_POLICY_DRAFT.md)를 읽는다.
이번 변경은 Markdown뿐이며 정책 채택·binding hash/vector·실행 코드·SQL을 추가하지 않는다.

[기존 identity 연결](workflow-identity-policy-review.md)·[Workflow 저장](workflow-reprocessing-storage/admission-and-identities.md)·
[WFP admission](workflow-persistence/queries-and-admission.md)·[기록](../../engineering/WORKFLOW_BINDING_POLICY_REVIEW.md)을 함께 읽는다.

## 비교 목적과 Go 소유권

| 목적 | Go 설계에 연결할 조건 |
|---|---|
| request namespace | 원 owner/operation/key fence. Book/profile·Core/Go transport prefix로 다른 공간을 만들지 않음. registry의 기존 public/internal 대응 보존 |
| same-key request binding | 검증된 원 source/pin·target/config·outputs/publish·reason·retry parent와 원 profile 의미 비교 |
| logical family | 기존 hash/원 bytes·profile 보존. hash 하나만으로 요청/실행 동등성을 단정하지 않음 |
| cross-key execution binding | exact source/pin·target/config/type·outputs/publish·실행 의미 정책 비교. reason/parent와 권한·retry 자격의 검사 목적을 구분 |

Record는 원 request mapping/logical family·ReprocessingRun을 소유한다. Workflow는 같은 Tx에 참여하는 Analysis 공개 능력의
source facts를 확인해 Record가 소비할 immutable 입력으로 매핑한다. Record에 Analysis interface/Domain/row를 전달하지 않는다.
binding은 개념적 사실 묶음이며 지금 공통 부모·공개 Binding DTO·전용 table·포괄적 Repository를 만들 이유가 아니다.
실제 소비자에 필요한 작은 Tx-bound 능력/함수 주입과 module.go 조립 경계를 유지한다.

## 타입·정규화·비교

채택 후 구현한다면 inbound는 wire 형식/필수·nullable를 검사하고 application은 원 profile/default·현재 authority·검증 source facts를 조합한다.
Domain은 확정된 값과 업무 불변식을 다루며 HTTP header/JSON map·SQL을 알지 못한다. req/res·C/Q/Result·Domain/View/row는 구분한다.
source/Config/Target 검증 없이 raw request hash·미검증 owner를 신뢰하지 않는다. 원 source pin 불명을 zero/null/default로 채우지 않는다.

Go의 nil만으로 omitted/null/미확인 상태를 모두 표현하지 않는다. profile이 동등하다고 명시한 경우에만 effective intent로 비교한다.
후보의 source Analysis omitted/null은 없음, publish omitted/true는 true다. retry parent null/publish null은 유효 입력으로 바꾸지 않는다.
versioned Analysis 포함 후보는 완전 Config 필수다. legacy에서 허용한 default는 원 resolved pin과 근거가 있어야 하며 현재 설정을 읽어 재해석하지 않는다.
이 규칙은 기존 JSON tag/DTO를 지금 수정하라는 뜻이 아니다.

구조체가 있다는 이유로 모든 비교를 Go == 또는 reflect.DeepEqual로 통일하지 않는다.
pointer 주소·slice nil/empty·map key 순서·JSON 원 bytes는 업무 동등성과 다를 수 있다. decimal·opaque ID·tuple의 기존 VO 규칙을 따른다.
필드별 목적이 드러나는 순수 비교 함수는 가능하지만 미사용 Equality interface·범용 serializer·새 binding digest를 선제 도입하지 않는다.
typed ID와 hash를 float64로 왕복하거나 하위 target/hash·미사용 component를 삭제해 부모 full tuple을 다시 만들지 않는다.

## reason과 retry parent

| 상황 | 후보에 따른 분기 |
|---|---|
| same key·reason/parent 변경 | request conflict. 같은 logical hash로 override하지 않음 |
| cross key·reason만 다름 | 각 요청 reason/권한 검증·audit 보존을 전제로 exact active/success 수렴 권장. 원 Run reason은 불변 |
| explicit retry | execution 동등성과 별도로 exact retryable FAILED parent/chain·effect 해소·현재 Guard·단일 successor를 검증 |
| 기존 create/commit UNKNOWN | 원 key/body/token/receipt로 조정. 새 업무 attempt를 생성하지 않음 |
| Worker 재claim·grant 갱신 | 기존 실행 재개. 새 public retry parent나 업무 attempt로 바꾸지 않음 |

retry parent를 execution equality에서 제외하는 것은 parent 검증을 생략하는 뜻이 아니다.
원 parent에 결속된 successor와 임의의 다른 chain을 구분하고 이미 active/success가 있으면 승인된 동일 chain으로만 수렴한다.
다른 reason을 새 mapping에 보존할 저장·retention과 원 receipt 의미는 ③ 및 lifecycle의 후속 조건이다. Run.reason 갱신으로 대체하지 않는다.

## Tx·현재 권위·오류

request fence 확보와 Guard 뒤 semantic claim을 나누되 decision은 같은 실제 PostgreSQL Tx에서 확정한다.
request/logical/execution 비교·retry 자격과 mapping/필요한 Run/Dispatch/lineage는 분리 commit하지 않는다.
서로 다른 Tx에서 '비교 성공'만 저장하거나 일반 Update/upsert로 Admission/BindOnce를 우회하지 않는다.
기존 Tx-bound capability·전체 writer lock/CAS 후보를 따르며 새로운 lock 순서를 이 문서에서 채택하지 않는다.

same-key 원 outcome replay에도 현재 Member/owner/Guard가 우선한다. 새 실행 eligibility와 원 receipt 읽기 권위를 구분해,
raw 소실/현재 registry 상태로 확정 원 outcome을 새 실패로 바꾸지 않는다. 불명 pin은 최신 source/config로 복원하지 않는다.
기술 손상/저장 오류·현재 권한 거절·binding conflict·commit UNKNOWN의 원인을 구분한다. 저장 손상을 409로 숨기지 않는다.
Domain/Application 결과에 HTTP status/header를 넣지 않는다. 새 error literal·No-Run receipt/새422는 이번에 도입하지 않는다.
외부 Compute/Storage I/O는 Tx 밖이다. HTTP 취소는 durable 작업 취소가 아니며 replay로 장기 작업 deadline을 연장하지 않는다.

## ① 범위 보완과 수용

Config가 적용되면 허용된 default까지 고정한 hash, 미사용일 때만 null이라는 ①의 권고를 연결한다.
기존 재처리 logical key 이력 유무를 확인해야 하며 기존 Revision/Compute hash 보존과 별개다.
이력이 없는 것으로 확인된 범위에는 alias를 선제 도입하지 않는다. 이력이 있거나 불명인 범위의 원 key/profile·중복 방지를 보존한다.
신규 root의 ID 문자열 규칙이 모든 Go ID/API를 문자열로 바꾸는 규칙은 아니다.

기존 WUC-05/WFP-P03/P11/P12·WR-G02/WR-DRAFT-01~14에 Context의 same-key/default·cross-key reason audit·exact source/outputs/publish·
retry chain/single successor·profile/Guard/UNKNOWN 사례를 연결한다. 새 수용 ID/실행 증거는 만들지 않았다.
OpenAPI/기술 Tx CI는 이 비교 의미·SQL 경합·권위/child 수용을 검증한 결과가 아니다.
다음은 ①/②의 명시 채택 범위를 확인하고 ③ 원 admission receipt를 논의한 뒤 ④ source pin 불명으로 진행한다. 업무 구현은 별도다.


## 후속 ③ 원 admission receipt

[Receipt 검토](workflow-receipt-policy-review.md)는 request별 binding/reason/시각·원 decision과 공유 Run/현재 View를 구분한다.
같은 Run 수렴이라도 새 key를 기존 요청이었던 것처럼 기록하지 않는다. 원202/현재FAILED·기록410/422·현재 trace/Guard·UNKNOWN/TTL을 연결한다.
①~③은 미채택이며 정확 채택 범위 확인과 ④ 불명 source pin이 후속이다.
