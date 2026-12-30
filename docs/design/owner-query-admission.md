# 인증된 Owner Query 준비 설계

상태: ADR-086의 두 metadata 단건 GET을 위한 production package 구현 범위(2026-11-24).
명시 생성한 capability까지 준비하며 HTTP route/Main·키/credential 공급·운영 활성화는 후속이다.
정본은 [채택 정책](https://github.com/refinvest-dev/context/blob/8f00652381ef3c81b9fd11b7e4e452c8f98c451c/docs/TRADING_REVIEW_OWNER_QUERY_AUTH_POLICY.md),
Core 구현은 [현재 authority 검토](../../engineering/MEMBER_AUTHORITY_CORE_REVIEW.md)를 따른다.

## 라이브러리와 profile

github.com/golang-jwt/jwt/v5 **v5.3.1**을 고정한다. [공식 release](https://github.com/golang-jwt/jwt/releases/tag/v5.3.1),
[parser 옵션](https://golang-jwt.github.io/jwt/usage/parse/)·[advisory](https://github.com/golang-jwt/jwt/security/advisories)를 확인했다.
실험의 자체 RSA parser를 production으로 복사/alias하지 않는다. 라이브러리는 RS256 서명/원 compact bytes
검증을 맡고 fixed method·strict base64url·JSONNumber를 사용한다. issuer/kid는 신뢰 snapshot만 선택한다.

라이브러리 기본 timestamp/audience coercion 대신 ADR-086을 명시 검증한다. header3/claims9/act.sub,
단일 string audience·integer NumericDate·positive decimal int64 subject·caller binding·TTL60/leeway5·
4096bytes를 검사한다. 라이브러리의 claims 검증 비활성화는 이 검증이 모든 경로의 필수 gate인 전제다.
unknown/duplicate/case-variant·잘못된 UTF8/escaped surrogate·분수/지수/문자열 시각을 거절한다.
유효한 U+FFFD 자체는 잘못된 surrogate와 구분하며 원문을 치환/정규화하지 않는다.

초기 RSA2048~4096/E65537·issuer512/kid/jti128 UTF8 bytes·key1~32·caller1~64/credential1~2는
구현 지원/자원 제한이다. public key·credential·CA snapshot은 복사하고 rotation은 새 capability 준비/교체로 다룬다.
키 배포 ack/reload·전체 fleet 회수·독립 보안 리뷰/부하 수용을 완료한 것으로 해석하지 않는다.

## 소유권과 폴더

| 위치 | 실제 책임 |
|---|---|
| platform/strictjson | 제품 의미 없는 exact-name/duplicate/Unicode JSON object 검사 |
| tradingrecord contract/owneradmission | raw 자격+resource ID 입력, 두 query와 안전 오류. owner override/목록/command 없음 |
| adapter/inbound/delegation | service credential·JWT profile→authority→기존 query 변환. delegation은 외부 입력 protocol target |
| port/outbound/authority | 위 gate가 소비하는 작은 current-state capability/검증 binding |
| adapter/outbound/coreauthority | Core HTTPS request/reply·credential/nonce/hash·제한 수신·오류 분류 |
| 자기 composition / 모듈 root | 내부 연결 / 공개 Options와 작은 query capability·소유 close 반환 |
| bootstrap | 기존 NewOwnerQueries를 연결하는 명시 생성. Main/HTTP를 mount하지 않음 |

platform에 Trading Review scope/audience·소유권을 두지 않는다. Adapter는 Application 구현을 import하지
않고 기존 공개 query capability/작은 함수를 소비한다. bootstrap은 모듈의 중첩 internal에 접근하지 않는다.
공통 DI framework/전역 service locator·새 Aggregate·빈 adapter/port를 추가하지 않는다.

## 실행과 수명

request Context/유한 local budget → 제한된 동시 admission → service credential → JWT signature/profile/actor
→ Core current authority(RPC 별도 budget, DB Tx 밖) → token 시간/Context 재확인 → 기존 Account/Book query.
이 마지막 query가 자신의 Tx 안에서 owner/parent/현재 Guard를 확인한다. allow/deny cache나 JWT/권한 lease의
장기 저장·Worker 전달은 없다. 같은 유효 위임 재사용에도 authority는 매번 다시 확인한다.

요청/RPC budget·동시 admission/connection 수는 명시 Options로 주입하고 production 숫자를 새로 고정하지 않는다.
상한 동시 요청은 대기열/goroutine을 만들지 않고 unavailable로 거절한다. Context는 CPU 검증을 강제 선점하지 않는다.
권위 거절/장애·binding 불일치/만료/취소에서는 business query를 호출하지 않는다. 사용자 raw owner는 입력에 없다.

Root는 capability와 소유 close를 함께 반환한다. close는 신규 admission을 막고 caller가 요청 drain/join 후
HTTP idle 자원을 해제할 때 호출한다. 내부 worker/retry/cache goroutine을 만들지 않는다. zero/닫힌 handle은 거절한다.
현재 runtime은 이 capability를 소유/연결하지 않으며 ADR-0007의 실제 활성화 gate를 유지한다.

## Core transport

신뢰된 고정 HTTPS endpoint만 허용한다. 자체 Transport를 생성해 임의 DialTLS/Verify hook·환경 proxy·redirect·
compression/cookie jar를 사용하지 않는다. 기본 TLS 검증과 최소TLS1.2·hostname/CA를 유지한다.
Core-target credential은 별도 getter로 공급하고 inbound 자격을 재사용하지 않는다.

매 요청 crypto/rand checkId를 생성하고 원 compact token hash/모든 identity·exp/revision·UTC checkedAt을
검증한다. active=false는 정확한4 fields, active=true는 정확한12 fields만 받는다. 중복/unknown/case/type·
size4096+1·status/media/no-store/content-encoding·전송/읽기 오류를 거절한다. raw 원인/token/URL을 wrapping하지 않는다.
실패 단계는 [고정 이름과 숫자로만](../architecture/16-runtime-foundation.md#회원-권한-확인-실패-진단) 관측하며 반환 오류는 합친 그대로 둔다.
application retry는 하지 않고 transport의 내부 안전 재시도까지 횟수/전역 exactly-once로 주장하지 않는다.

## 검증과 남은 범위

Kotlin public vector, 실제 TLS의 allow/deny/장애·응답 binding·header/Unicode/크기·취소/timeout·신뢰 snapshot·
닫기/동시 admission, 기존 PostgreSQL owner/parent/삭제 Guard를 검증한다. 단위/통합 테스트는 각 소유 경계에 둔다.
실험 package를 production에서 import하지 않는다. Kotlin 고정 fixture와 새 producer 실행·실제 Core DB authority는
각각 구분하고 network/TLS server가 contract fixture이면 실제 Core endpoint라고 보고하지 않는다.

Core 회원 초기화/승인 backfill·DDL/ID/단일 writer/backup restore·secret/키 공급·TLS/callback 부하·실제
Core→Go HTTP DTO/오류·trace/취소와 business route/Main/readiness 연결은 후속이다. 문서/기술 CI로 운영 수용을 완료하지 않는다.
