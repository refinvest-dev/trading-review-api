# Workflow identity/hash 순차 정책 논의 연결

> **2026-11-15 채택 후속:** [현재 채택 정책](workflow-policy-decisions.md)·[기록](../../engineering/WORKFLOW_POLICY_ADOPTION_REVIEW.md)이 우선한다.
> 아래는 채택 전 검토/당시 source·미확정 상세다. 과거 미채택 표기로 이번 명시 채택을 취소하지 않는다.
> exact 계약·수명/삭제·profile/legacy는 관련 구현 전 문서 설계로 확정하며 새 업무 구현/활성화는 별도다.

## 채택 전 검토와 남은 상세


상태: **①의 미채택 권장 후보 연결**, Context [PR](https://github.com/refinvest-dev/context/pull/68) `8d30471969ff75882ebe9107a9353987da919e62` 기준이다.
[정책 논의안](https://github.com/refinvest-dev/context/blob/8d30471969ff75882ebe9107a9353987da919e62/docs/TRADING_REVIEW_REPROCESSING_IDENTITY_POLICY_DRAFT.md)의 field/scalar/null recipe를 검토하며
기존 key와의 byte 동등성·제품 채택·Go 구현 승인을 주장하지 않는다. 이번 Go 변경은 Markdown뿐이다.

[consumer 판정](workflow-consumer-review.md)·[기존 WP 연결](workflow-contract-review.md)·[Port/SQL](workflow-persistence/README.md)·
[통합 판정](workflow-decisions.md)과 함께 읽는다. 실제 검사/전파 상태는 [기록](../../engineering/WORKFLOW_IDENTITY_POLICY_REVIEW.md)을 따른다.

## 후보와 Go 경계

| Context의 제안 | Go 적용 조건 |
|---|---|
| 검증 Member owner와 ownerId field | Record가 확인한 typed owner/Book facts를 사용. body/header/caller service를 그대로 hash owner로 쓰지 않음 |
| ownerScope는 내부 개념 | 소유권·계층/Scope Guard를 생략하거나 새 serialized scope object를 자동 추가하지 않음 |
| 신규 profile ID 문자열 | typed numeric owner/Book의 검증된 값을 canonical decimal string으로 표현하는 후보. 모든 opaque ID를 numeric parser로 바꾸지 않음 |
| optional hash 명시 null·항상 일곱 key | '입력 없음'과 '검증하지 못함'을 구분. profile이 채택되면 omitted/null을 실제 bytes로 대조할 필요가 있음 |
| 일곱 필드/정렬/UTF-8·SHA-256 | 실행 코드/새 vector는 미작성. 일반 JSON map·현재 runtime default의 출력이 recipe와 같다고 가정하지 않음 |
| profile은 root 밖 metadata | 정확 literal/API/DB field는 미정. 새 namespace/unique 공간으로 legacy 충돌을 우회하지 않음 |

현재 owner는 resource의 업무 소유자이며 actor/service·사용자 위임의 subject 검증과 별개다.
hash가 일치해도 현재 Member·Record owner/Guard 확인이 필요하다. Worker도 과거 key로 접근권한을 연장하지 않는다.
Book의 Account 소속은 현재 모듈 불변식/권위로 검증하며 Account를 새로운 root field로 넣지 않는다.

## typed facts와 모듈 소유권

채택 후 구현한다면 logical field 선택·source/target/Config pin 검증과 recipe는 tradingrecord 업무 책임으로 둔다.
`platform/identity`의 Snowflake 생성 알고리즘이 재처리 업무 root/owner 의미를 소유하지 않는다.
표준 SHA-256/직렬화의 기술 공유가 필요해도 실제 소비자·반복이 확인될 때 분리하며 선제 BaseIdentity/Hasher interface를 만들지 않는다.

동일 함수가 필요하다는 이유로 모든 Use Case에 interface를 강제하지 않는다. pure 함수/작은 소비자 능력과 module.go/공개 Facade 경계를 유지한다.
Domain·application은 구체 HTTP/SQL adapter를 모르며, bootstrap이 모듈 중첩 internal에 직접 접근하지 않는다.
새 package·Aggregate·port/adapter·hash 함수는 이번 문서 작업에서 생성하지 않는다.

request DTO의 원 문자열/전달된 hash가 곧 검증 facts는 아니다. source/target의 정본 hash와 정확 profile을 확인한 typed 값만 사용한다.
source pin이 불명인데 zero hash·null/빈 문자열·최근 값으로 Root를 만들어서는 안 된다. 이 처리/receipt는 ④의 후속 정책이다.
JSON ID를 float64로 왕복하지 않고 원 legacy UUID·ID/token을 보존한다. hash 계산 과정에서 Snowflake나 attempt ID를 새로 발급하지 않는다.

Go의 nil/zero value와 계약상 없음·미검증은 구분한다. optional nil 필드에 omitempty를 적용해 key를 없애면 이 후보와 다른 bytes가 된다.
이 문장은 기존 JSON tag를 변경하라는 지시가 아니다. 채택된 profile별 explicit encoding과 cross-consumer byte 검증이 필요하다.
root 원문·source hash/owner·credential을 error/log/metric에 무분별하게 남기지 않는다. hash를 썼다는 사실이 비식별화 증거는 아니다.

## legacy와 profile 비교

기존 profile이 numeric ID나 optional 생략을 사용했다면 신규 string/null 표현과 digest가 다를 수 있다.
canonical JSON의 field 이름을 ownerScope에서 ownerId로 바꾸는 것도 byte 변경이며 단순 내부 변수 rename으로 처리하지 않는다.
해당 기록의 원 bytes/key/profile·receipt/ID·성공/active 관계를 보존해야 한다. 신규 alias/compatibility는 검증된 범위만 허용한다.

기존 Reprocessing history가 저장돼 있다고 가정해 migration 틀을 선제 생성하지도, source에서 구현을 못 찾았다는 이유로 운영 history가 없다고 가정하지도 않는다.
profile metadata만 추가한 별도 unique 공간에서 기존 성공을 재계산하거나, public namespace에 profile/Book을 추가해 충돌을 우회하지 않는다.
같은 digest라도 profile 의미가 불명하면 execution 동일성/원 receipt를 추정하지 않는다.
동등성/이관을 검증할 수 없는 범위는 활성화를 보류한다. same actual PostgreSQL Tx/단일 TR writer·legacy 보존 원칙은 유지한다.

## 뒤 세 논의와 구분

①은 logical key의 의미와 신규 bytes 후보에 한정한다. source pointer/outputs/publish·원 요청의 omitted/default는 ②에서 비교 목적을 나눈다.
특히 retry parent를 request binding과 execution binding에 어떻게 적용할지 이번에 채택하지 않는다.
원 admission outcome/Commit UNKNOWN·현재 trace는 ③, 정상 legacy source의 pin 부족과 기술 오류·Run 없는 거절 대안은 ④다.
앞선 논의의 No-Run receipt/새422를 기존 DTO/Domain/App outcome에 선제 반영하지 않는다.

[WFP admission](workflow-persistence/queries-and-admission.md)의 원자 경계·현재 Guard·phase-aware 결과는 유지한다.
새 policy 문자열/Hash type을 Domain 공통 부모나 일반 Save/Update에 섞어 Admission/BindOnce/Publication을 우회하지 않는다.
private R2/A2·bounded publication·ACK·actual absence/수명·Member/commit 선형화는 기존 열린 WF/WR gate다.

## 판정과 다음 단계

현재 완료한 것은 ①의 후보/대안·호환성 주의점과 Go 소유권을 문서화한 범위다. 정책 채택/byte 보존 검증/구현은 완료하지 않았다.
hash 입력 recipe의 서술만으로 golden vector·legacy key 호환성·실제 경합/SQL/HTTP/Compute 수용을 증명하지 않는다.
기존 schema/예제 검사와 Go 기술 CI가 성공해도 새 hash를 검증한 결과로 보고하지 않는다.

후속은 ①의 정확한 채택 범위를 확인한 뒤 ② request/execution binding을 순차 논의한다. ③ receipt·④ source pin은 이후다.
recipe/profile·legacy/child 경계가 정해지면 필요한 vector와 원 bytes/충돌/복구·current Guard 수용을 기존 WR-G02/WUC/WFP에 연결한다.
원 semantics/해시·namespace·ID/token과 새 업무 구현 전환 경계는 유지한다.


## ① 채택 권고 범위 보완·② 후속

[후속 binding 검토](workflow-binding-policy-review.md)가 연결하는 최신 Context 후보에서 ①의 권고/활성화 조건을 분리했다.
Config가 적용되면 허용된 default까지 고정한 hash를 사용하고 미사용일 때만 null을 제안한다. versioned Analysis 포함 후보는 완전 Config 필수다.
기존 재처리 key 이력 유무와 기존 Revision/Compute hash 보존을 구분하며 이력이 없음을 확인한 범위에는 alias를 선제 도입하지 않는다.
모든 Go/API ID를 문자열로 바꾸는 결정은 아니다. ①/②는 계속 미채택이며 원 source/정본 hash·runtime을 수정하지 않는다.
