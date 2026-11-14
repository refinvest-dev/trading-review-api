# 재처리 접수·원 identity·실패 receipt

상태: [저장 설계](README.md)의 기술 우선안. WP01~03의 제품 의미는 미채택
[Context 접수 후보](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_WORKFLOW_CONTRACT_DRAFT.md)·
[identity 후보](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_REPROCESSING_IDENTITY_DRAFT.md)가 소유한다.
여기서 새 output selector/retry parent·오류 Run 연결 schema·logical hash를 채택하지 않는다.

## 다른 네 identity

| identity | 비교/고정 대상 | 금지 |
|---|---|---|
| public request | 기존 owner+operation+key namespace·원 요청 의미/응답 종류·Run mapping | Book/outputs를 namespace에 추가해 같은 key 충돌 회피 |
| ADR-062 logical key | 원 canonical source content/optional Analysis hash·exact target/config hash·owner/Book/type projection | reason/시간/attempt·outputs/publish를 편의상 root에 추가 |
| full binding | exact source IDs·원 resolved target/config·type·요청 outputs/publish·원 policy/profile | 같은 content hash의 다른 Revision에 기존 Run 재라벨 |
| child/Compute effect | parent Run/업무 attempt/child 역할·고정 child/dispatch·create/grant/ACK 각 key/body/pin | public/logical key를 원격 key로 재사용·HTTP 재시도로 업무 attempt 증가 |

Versioning의 ownerId와 Persistence의 ownerScope·nullable hash projection의 exact bytes/vector는 WR-G02의 gate다.
필드 이름을 통일하거나 Compute request fingerprint에서 역산해 canonical logical root를 새로 만들지 않는다.
동일 logical에 다른 source/output/publish binding이면 Context의 conflict 우선 후보를 따른다. 유효한 다른 요청도 막힐 수 있으므로
허용 확대는 identity version/alias·legacy mapping을 먼저 설계한다. 새 SQL unique로 정책을 대신 결정하지 않는다.

## WUC-05 짧은 접수 Tx

1. strict req→Command, 현재 service/위임/authority와 owner/source 관계를 검증한다. 운영 reason은 운영 권한을 대신하지 않는다.
2. known key preflight로 최초 resolved pin/receipt를 복구한다. current registry로 replay 내용을 다시 선택하거나 이 읽기만으로 응답을 확정하지 않는다.
3. 신규 요청의 exact source/target/config·type별 지원/availability를 확인한다. nearest fallback·raw backup 복원·Finding-only의 full analytics 대체는 없다.
4. 같은 실제 Workflow Tx에서 request fence→carrier/parent·현재 Guard→원 semantic 비교→필요 logical fences→Run 순서로 판정한다.
5. 정상 신규는 source/target/정책·Run·원 Dispatch/child 계획 참조·public/logical mapping을 원자 저장한다. child Compute/Storage I/O는 Tx 밖이다.
6. commit 뒤 receipt의 접수 의미와 현재 허용 Run View를 응답한다. Worker가 먼저 실패해도 원 접수 202를 소급 422로 바꾸지 않는다.

active/success를 재사용할 때도 exact full binding·현재 권위·원 receipt를 검증한다. 다른 request key의 mapping은 같은 원 Run을 참조할 수 있으나
그 때문에 새 dispatch/child가 생기거나 원 publish 의도가 바뀌지 않는다. current registry 장애가 원 known receipt를 새 실패로 덮지 않는다.
존재/상태·exact source tuple이 불명확하면 임의 hash/default로 실패 Run을 완성하지 않는다. legacy/identity와 오류 기록 범위는 WR-G01/02다.

## WP02 후보 — business 실패를 commit하는 경계

| 사건 | 저장/반환 후보 |
|---|---|
| malformed·인증 실패·foreign/현재 접근 차단 | 새 Run/Dispatch 없음. 원 operation 오류·존재 숨김 유지 |
| 접근 가능한 retained source이나 raw 부재·확정 version/compatibility 실패 | 원 full binding/실패 Run·request mapping·실패 decision/응답 의미 receipt를 같은 Tx에 저장, Dispatch 없음 |
| registry 일시 장애·Tx/commit UNKNOWN | 확정 business 실패로 저장하지 않음. 원 효과/권위 복구 |
| 정상 접수 이후 준비 실패 | 전용 FinishFailure가 현재 Run을 terminal 처리. 최초 admission receipt는 유지 |

WP02를 채택한다면 **durable rejection은 commit 가능한 decision**이어야 한다. callback에서 일반 error로 반환하면 Runner가 rollback하므로
실패 Run/receipt까지 사라진다. 반대로 실제 DML/Guard·identity 오류를 삼켜 commit해도 안 된다.

```go
// 미채택 WP02를 채택할 경우의 설명용 단편. 타입/import/실제 선언은 생략했다.
var outcome AdmissionOutcome
err := admissionTx(ctx, func(txCtx context.Context, records RecordAdmission, analysis AnalysisSource) error {
    facts, err := collectAdmissionFacts(txCtx, records, analysis, command)
    if err != nil {
        return err
    }
    outcome, err = records.Admit(txCtx, command, facts)
    return err // 저장/권위 실패는 rollback. 영속화할 rejection은 outcome의 decision이다.
})
if err != nil {
    return AdmissionResult{}, err // commit UNKNOWN도 확정 rejection으로 바꾸지 않는다.
}
return projectCommittedAdmission(outcome) // commit 이후 Result 또는 안전한 business 오류로 변환
```

collectAdmissionFacts는 Workflow가 각 capability의 같은 Tx DB 사실을 확인·매핑하는 설명용 함수다. 외부 I/O는 없다.
Record가 소비하는 facts는 Record 공개 계약의 불변 입력이며 Analysis interface/Domain 의존성이 아니다.
Record는 Analysis를 import/호출하지 않는다. 실제 source 확인에서 business rejection에 해당하는 사실과 권위/저장 오류를 구분하고
모든 부적합을 collect 단계 error로 반환해 WP02 기록을 rollback하지 않는다. 메서드/DTO/조립은 후속 Port에서 좁힌다.
Application outcome은 HTTP status/header를 소유하지 않는다. 원 실패 의미/code·채택 contract profile을 보존하고 inbound mapper가 원 응답을 재현한다.
원 410/422 receipt를 replay에서 202로 바꾸거나 202 receipt를 현재 FAILED 때문에 422로 바꾸지 않는다.
실패 Run을 응답에 연결할 wire는 미확정이며 임의 header/field를 추가하지 않는다.

## WP03 후보 — explicit retry와 Worker 재개

같은 public key는 최초 receipt/Run replay다. 새 명시 retry는 채택된 request에서 새 key+정확 FAILED parent를 받아
동일 full binding/logical key 아래 새 Run/업무 attempt·retryOf를 원자 저장하는 후보다. 원 FAILED·원 mapping은 불변이다.
논리 fence 아래 active/success·이전 dispatch/create/발행 effect와 원 child 차단을 확인하고 동시 retry의 single successor를 검토한다.
FAILED라는 상태만으로 원격 실행 종료·UNKNOWN 해소를 증명하지 않는다. 안전한 새 실행 조건은 child profile/원 effect fence와 함께 검증한다.
UNKNOWN/CANCELLED·영구 source 부재를 자동 retry로 바꾸지 않는다. Go 재claim/동일 원격 요청 재전송은 같은 Run/원 intent 재개다.
attempt/version overflow·불일치 lineage·cycle/self-parent는 거절하고 새 public retry endpoint/enum을 만들지 않는다.


## 순차 binding·receipt 상세화

[② binding](../workflow-binding-policy-review.md)은 위 full binding의 same-key 요청 비교와 cross-key 실행/명시 retry 자격을 구분한다.
[③ receipt](../workflow-receipt-policy-review.md)는 기존 Run 수렴에도 key별 binding/reason/접수 시각·원 decision을 따로 보존하는 후보를 연결한다.
위 '원 receipt 검증'은 새 key가 기존 요청의 binding/reason/시각을 그대로 복사한다는 뜻이 아니다.
원202 뒤FAILED와 기록410/422를 현재FAILED만으로 구분하지 않는다. 동일FAILED의 원 admission 종류 계승도 미채택 권장이다.
commit 확인 전 임시 outcome 노출·post-commit projection 실패의 새 Dispatch/rollback·UNKNOWN SELECT miss 추정을 금지한다.
exact 저장 모델·retention/삭제·④ 불명 pin/receipt·실제 수용은 여전히 후속이며 새 schema/hash·SQL/업무 코드는 추가하지 않는다.


## 불명 source pin의 분류/거절 후속

[④ source pin](../workflow-source-pin-policy-review.md)은 정상 legacy 부족과 기술 장애/손상·원 receipt UNKNOWN을 구분한다.
지원 source 제한과 별도 versioned No-Run 영속 거절은 미채택 후보이며 위 WP02의 기존 pin 확정 FAILED Run·현재422를 바꾸지 않는다.
불명 pin/logical key를 만들거나 RunID nil/0으로 기존 Result를 통과시키지 않는다. 원 request fence/현재 Guard·판정 evidence/Tx가 필요하다.
No-Run 수명/삭제·복구 후 새 key의 정상 logical 수렴·schema/consumer·실제 경합/운영은 열린 조건이다. 새 Store/SQL/업무 코드는 추가하지 않는다.
