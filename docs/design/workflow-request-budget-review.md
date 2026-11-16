# ADR-082 요청 예산 검토 연결

> **후속 채택(2026-11-16):** [ADR-082 확정 정책](workflow-request-profile.md)이 현재 기준이다.
> 아래 ADR-082의 미채택·권고·수치 보류/int32 후보는 검토 당시 기록이다. 원 관측/고정 source는 보존하며 현재 정책을 덮어쓰지 않는다.
> 신규 profile 원칙·상한·압축 미지원/400·413·415는 채택됐고, 정확 wire/consumer·실제 검증/활성화는 별도다.

상태: **수치 검토·정책 결정 대기**, 2026-11-16. Context [PR](https://github.com/refinvest-dev/context/pull/78)·[고정 검토](https://github.com/refinvest-dev/context/blob/88431c7074c465c5946f2a00753f9583b6144739/docs/TRADING_REVIEW_REPROCESSING_REQUEST_BUDGET_REVIEW_DRAFT.md)를 읽는다.
ADR-082는 미채택이고 API/checker/hash·업무/SQL 구현을 변경하지 않는다. ADR-080/081의 확정 namespace·원 receipt/No-Run·수명은 유지한다.

## 관측과 설계에 반영할 차이

| 관측 | Go에서 지킬 것 |
|---|---|
| 기존8개 synthetic request 예제는 compact JSON1648~2363bytes·container depth4 | 실제 모든 허용 입력의 최대값·최대 heap·운영 caller inventory로 보지 않음 |
|256byte key·4096 terms·ASCII200자 version의 body는1,893,969bytes | 개수/문자 상한을 만족해도 body 상한을 넘을 수 있음 |
| 같은 key/count에86자·UTF8 256bytes version은 compact2,123,345bytes·ASCII escape3,167,825bytes | decoded field byte와 wire JSON byte는 다름. 한 직렬화 결과만 기준으로1MiB를 보장하지 않음 |
| 현재 VersionIdentifier는 maxLength200. ASCII256자는 거절,86자/256bytes 값은 구조 허용 | UTF8 byte 후보로 기존 문자 한도를 대체/완화하지 않음 |
| 같은 object도 trailing JSON whitespace로1MiB 경계 앞/같음/초과가 됨 | Content-Length·parsed object 크기만으로 실제 body budget 판정하지 않음 |

두 큰 payload는 **현재 DRAFT 구조만** 검사했다. registry/terms/source/lineage/hash가 실제 유효한 request라는 뜻은 아니다.
같은 기본 구조의 compact body에서1MiB 안의 fit 수가2266/2021로 나왔지만 이를 새 제품 terms 개수로 고정하지 않는다. 다른 필드/encoding이면 달라진다.

## 단위·적용 순서의 경계

body·필드 UTF8 bytes·문자 수·map 개수·container depth는 각각의 계약이다. 최종 profile은 이 조건을 모두 만족해야 하며 모든 최대값의 동시 허용을 보장하지 않는다.
root object depth1, object/array마다1 추가, scalar0이라는 측정 정의를 명시했다. 빈 container도 포함한다.
별도16/17 깊이 구성은 request shape/parser 수용을 검증한 것이 아니다. Go decoder의 실제 token/stack/취소·bounded 수신을 구현했다고 주장하지 않는다.
HTTP content encoding이 허용되면 수신/해제 후 budget과 해제 과정의 제한이 필요하다. MaxBytesReader 또는 JSON maxLength 하나가 모든 한도를 대신하지 않는다.
정확 body/depth 수치·허용 encoding·처리 위치·400/413 우선순위·safe code·Core relay/Web은 구현 전에 계약으로 확정한다. 현재 route에 새 status를 먼저 적용하지 않는다.

## 계층별 후속 요구

| 경계 | 요구 |
|---|---|
| inbound | 최종 profile의 byte/depth/presence/정밀도/중복/타입을 bounded하게 검증. library의 관대한 parse가 계약 수용은 아님 |
| application/domain | 원 exact Target/Config/descriptor·현재 authority/Guard 유지. 초과 body를 잘라 접수하거나 business No-Run/FAILED로 위장하지 않음 |
| Compute adapter | 원 pin/Config·hash·inputIdentity/fingerprint 유지. body를 줄이려고 미사용 Target/terms를 생략하지 않음 |
| persistence/crypto | wire1MiB를 ciphertext/필수 witness/전체 aggregate 상한으로 복사하지 않음. envelope overhead·legacy/동수명 자료·역할별 상한 별도 |
| configuration | 새 budget/단위를 제품 계약과 일치시킴. 배포 환경별 임의 축소로 key replay 의미를 바꾸지 않음 |

Go의 string len은 byte 수 관측에 쓸 수 있지만 JSON Schema 문자 한도·실제 identifier grammar도 별도로 적용해야 한다. map/slice/RawMessage의 복사와 정확 integer·time 표현 규칙은 기존 문서를 따른다.
저장 타입 편의로 int32 제품 상한을 추가하지 않는 방향을 권고한다. 기존 양수·JSON/hash 안전 범위는 유지하며 원 숫자를 float/coercion으로 고치지 않는다.

## 채택 범위와 다음 작업

구조/검증 원칙·수정 시각 입력·저장 타입 기반 int32 제한 배제의 명시 채택 여부를 확인 중이며, 이번 측정으로 자동 채택하지 않는다.
1MiB/depth16·256bytes/zone128/terms4096 수치는 아직 후보다. 실제 caller/legacy·ingress/decoder·memory/consumer를 확인한 뒤 확정한다.
[최신 profile 리뷰](workflow-request-profile-review.md)·[engineering 기록](../../engineering/WORKFLOW_REQUEST_BUDGET_REVIEW.md)을 함께 읽는다.
격리 SQL 검증 계획은 별도 기술 범위이며 실행하지 않았다. 이 측정은 SQL/업무 구현이나 HTTP/E2E·메모리/성능 수용이 아니다.
