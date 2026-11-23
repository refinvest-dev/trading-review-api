# Member Authority 연결과 TLS 검증

> **2026-11-23 정책 갱신:** Context ADR-086이 두 metadata 단건 GET의 보안·authority 정책을 채택했다.
> [현재 적용 지도](../design/owner-query-auth-policy.md)가 우선하며 아래 DRAFT/미채택 표기는 원 source·격리 실험 당시 기록이다.
> JWT 수명/크기와 authority binding은 확정됐고 요청 budget 수치·실험 자원 상한·실제 issuer/state·HTTP/운영 수용은 별도다.

상태: **미채택 protocol의 격리된 transport 실험**. context ADR-074·Member authority/키 운영 보완안이
제품 계약의 검토 위치다. 이번 Go 코드는 experiments/memberauthority에만 있고 production이 import하지
않는다. API/Worker route·archive·DB schema·baseline은 그대로다.

## 이번에 정한 설계 경계

Core/Gateway가 보낸 사용자 위임과 실제 service identity를 먼저 검증한다. 그 결과를 Core 권위
endpoint에 확인한 뒤 기존 TradingRecord owner/parent/삭제 Guard를 조회한다. authority는 Go의
Member table 직접 조회를 대신하는 Core auth 책임이다. 현재 Core에는 별도 접근 차단 상태나
authority endpoint가 없으므로 기존 Member existence/role 조회를 그대로 연결하지 않는다.

초안은 Go→Core의 `POST /internal/trading-review/v1/delegations/check`와 독립된 Core-target credential을
사용한다. 원 inbound credential은 전달하지 않는다. 원 위임 actor는 core-api/gateway이고 authority
service caller는 trading-review-api다. 서로 바꿔 쓰지 않는다.

Core는 원 위임 검증과 Member/caller/kid/jti 권위 상태를 판정하고 이번 nonce/hash에 묶인 결과를
반환한다. 새 판정이 철회 commit 이후의 권위 snapshot을 사용하면 허용할 수 없으며, 이미 허용한
짧은 read까지 전역적으로 회수하는 계약은 아니다. authority 허용과 Go resource Guard는 별도다.
policyRevision/checkedAt을 장기 권한으로 저장하거나 allow를 캐시하지 않는다.

## 실제 transport 실험

실제 코드는 [client.go](../../experiments/memberauthority/internal/authority/client.go), 검증은
[authority_test.go](../../experiments/memberauthority/authority_test.go)에 있다.

- endpoint는 고정 HTTPS path이며 userinfo/query/fragment·redirect를 거절한다. 복제한 transport에서
  proxy/compression을 끄고 신뢰 CA/server identity·TLS 최소 버전을 유지한다. InsecureSkipVerify는 거절한다.
- service credential은 신뢰 snapshot getter로 매 호출 얻는다. getter는 신속·비차단·Context 협조 함수다.
  Context가 임의 함수나 goroutine을 강제 종료하는 기능은 아니다.
- 매 요청 crypto/rand 128-bit checkId를 만들고 원 token bytes SHA-256·원 actor와 결속한다.
- caller Context와 더 짧은 RPC budget을 적용하고 header/body/connection 수를 제한한다.
  body는 최대 4096+1 bytes만 읽는다. 큰 Compute 결과 수신의 streaming 구현을 뜻하지 않는다.
- 200 JSON/no-store를 확인하고 중복·대소문자 변형·알 수 없는 field, extra JSON, inactive의 신원
  추가를 거절한다. Go JSON struct decoder의 case-insensitive matching만으로 exact field를 보장하지 않는다.
- active binding을 이미 검증한 sub/actor/iss/aud/scope/jti/exp와 비교하고 빈값/범위 불일치를 거절한다.
  inactive는 ErrDenied, transport/protocol/서비스 인증 실패는 ErrUnavailable다. 원문 URL/key/token 오류를
  wrapping하지 않는다. caller Context 오류는 표준 cancellation/deadline으로 유지한다.
- application retry·allow/deny cache를 두지 않는다. transport 내부의 전송 전 안전한 retry를 직접
  구현하거나 횟수 보장으로 주장하지 않는다. Close는 사용자가 join한 뒤 idle connection을 해제한다.

Expected struct는 **검증 완료 값이라는 호출 규약**이다. Go exported field만으로 서명 검증을 증명하지
않는다. 이번 client는 JWT verifier가 아니며 synthetic token fixture만 받았다. production 적용 시
inbound verifier→authority→application actor의 단일 경로를 실제 서명/오류 시험으로 검증해야 한다.

## Production 포팅 순서

1. Core auth의 상태/issuer/credential registry·endpoint와 schema 초기화·키 운영을 구현한다.
2. Go inbound의 검증된 principal과 작은 Member gate interface/함수를 실제 소비자 기준으로 정의한다.
   authority adapter는 DB Tx 밖에서 동기 호출하며, handler는 application 구현이나 Store를 받지 않는다.
3. 허용 후 bootstrap.NewOwnerQueries에 Member ID를 전달한다. Book/Account의 현재 삭제 Guard는
   기존 module application에서 다시 검사한다. Worker에는 사용자 JWT를 저장하지 않는다.
4. 새로운 HTTP DTO로 명시 변환하고 기존 ErrorResponse와 proxy mapping을 적용한다. prototype의
   기술 struct나 client handle을 module public contract에 넣지 않는다.
5. shutdown에서 신규 요청 중단→Context 취소/drain→요청 join→HTTP idle 자원 정리를 연결한다.

지금은 빈 platform/security/memberhttp adapter를 만들거나 experiment를 production에서 import하지 않는다.
Core→Go→Core callback 동안 Core proxy가 DB Tx/authority용 자원을 쥐고 대기하지 않도록 실제 부하·
동시성 한도를 시험한다. authority→Go 역호출이나 public proxy 재진입을 추가하지 않는다.

## 검증의 해석

[실험 보고서](../../engineering/MEMBER_AUTHORITY_SPIKE.md)는 TLS/redirect/proxy·body/header·cancel·
binding·service credential 교체를 실제 HTTP로 검증한다. fixture의 inactive 전환은 Core DB commit이나
실제 signing key/jti 철회를 재현한 것이 아니다. Shared JSON fixture는 protocol shape에만 쓰며
context와 byte 일치를 검사하고 pin을 기록한다. 전체 snapshot 자동화가 구축됐다는 뜻은 아니다.

JWT 서명·Member authorization migration/backfill·권위 DB/replica 일관성·origin session 연계·키 운영
실행·Core proxy 부하·실제 HTTP→Go→DB E2E와 DB baseline은 남아 있다. ADR-074는 계속 DRAFT다.

## 실제 서명 후속 실험

[20번 설계](20-delegation-ingress.md)에서 실제 RSA 검증→TLS client를 연결했다. 이 문서의 synthetic fixture
검증 범위는 그대로이고 새 테스트는 실행 중 생성한 키/토큰을 쓴다. Core issuer/권위 DB·배포 교체는 여전히 미구현이다.

## Core 판정 capability 후속

[Core 실제 상태/판정·HTTP 준비 검증](../../engineering/MEMBER_AUTHORITY_CORE_REVIEW.md)은 별도 Core source의 primary snapshot·Tx/CAS/철회·strict signature/service-only MVC를 검증했다. 위 synthetic transport 실험을 대체하거나 Go production 인증으로 승격하지 않는다. 운영 회원/DDL·키 공급·TLS/callback과 Go 업무 연결은 별도다.
