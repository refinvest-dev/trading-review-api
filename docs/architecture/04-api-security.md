# API·인증·권한·멱등성

초기 Core→Go, 이후 Gateway→Go는 HTTP/JSON이다. Go→Compute는 기존 HTTP 계약을 유지한다.
gRPC를 미리 병행 구현하지 않는다. 필요가 검증되면 inbound adapter 추가로 검토한다.
내부 모듈 호출은 RPC가 아니며 같은 프로세스/Tx를 공유한다.

## 신뢰 경계
Core는 브라우저 인증과 cookie CSRF를 검증한다. Go는 서비스 인증과 서명된 짧은 수명의 사용자
위임 토큰을 검증한다. TLS 위 서비스 credential과 사용자 위임은 다른 책임이다.
발급자의 공개키로 서명/허용 알고리즘/issuer/audience/expiry/not-before를 검증한다.
사용자 subject는 안정된 내부 Member 식별자이며 외부 응답·로그에 그대로 노출하지 않는다.
호출 서비스 식별자도 검증하여 위임 토큰과 실제 서비스 인증 주체의 불일치를 거절한다.
기존 Compute 공용 key에 사용자 위임 권한을 추가하지 않는다.
외부에서 받은 내부 identity 헤더를 제거하고 신뢰 경계에서 재구성한다.
body ownerId는 인증 근거가 아니다. Application은 검증된 Principal만 받는다.

향후 Gateway는 인증 발급자가 될 필요가 없다. 인증 서비스 발급/교환 토큰을 전달할 수 있다.
키 rotation/JWKS 캐시·장애 정책, 정확한 claim/header, token TTL, audience 문자열, 회원 정지/탈퇴
즉시 반영 정책은 wire 설계에서 확정한다. 짧은 TTL만으로 즉시 철회를 보장한다고 쓰지 않는다.
Worker는 사용자 JWT를 DB에 저장하지 않는다. 승인된 owner/input을 저장하고 실행·발행 Guard를 재확인한다.

## 소유권
Principal → Account.owner → Book.account → Import/Revision/Analysis 소속을 Go가 검증한다.
ID가 둘 이상 있으면 실제 소속 관계도 검증한다. 생성 owner는 Principal로 결정한다.
타 사용자 리소스와 없는 리소스는 404, 인증 실패는 401, 일반 기능 권한 부족은 403 방향으로
기존 OpenAPI와 정합성을 맞춘다. 삭제된 소유 리소스 응답은 기존 lifecycle 계약을 따른다.
소유권 확인과 Scope 접근 가능 여부는 별도 조건이다. stale bool을 받아 발행하지 않는다.
Artifact/Evidence 접근과 grant 발급·소비도 같은 규칙을 따른다.

## 멱등성
사용자 변경 요청은 브라우저에서 만든 키를 Core가 그대로 전달한다.
범위는 owner + operation + key이며 대상 ID를 포함한 semantic request fingerprint를 비교한다.
같은 요청은 기존 접수 결과/Run을 반환, 다른 요청은 conflict, 동시 중복은 DB unique/CAS로 차단한다.
Run/Dispatch/접수 멱등성 기록은 같은 Tx에 저장한다. 재응답에도 현재 권한·삭제 정책을 적용한다.
현재 정본은 1~128자의 opaque ASCII `[A-Za-z0-9._~-]` key와 owner+operationId namespace다.
대상 scope/ID는 semantic payload fingerprint로 비교하며 namespace에 임의로 추가하지 않는다.
TTL·만료 복구 등 미정 부분은 lifecycle/OpenAPI와 대조한다. timeout 후 새 키를 만들지 않는다.
외부 Idempotency Key, Compute logical key/attempt, ACK ID, trace ID를 서로 대체하지 않는다.
업로드는 동일 원칙에 더해 role/hash/불완전 object cleanup을 기존 업로드 계약대로 처리한다.

## 오류·관측
기존 공개 오류 code와 envelope를 유지하는 것이 우선이다. RFC 9457 도입은 context OpenAPI에서
명시적으로 호환성을 검토한 후 한다. 이 문서만으로 기존 응답 형식을 교체하지 않는다.
계층별 오류·메시지·진단·panic/취소는 [24번](24-error-contracts.md)을 따른다.
HTTP 접수 실패와 접수 이후 Run failure를 구분한다. 내부 SQL/stack/token을 응답에 포함하지 않는다.
traceparent/tracestate를 Core→Go→Compute로 전달하고 검증한다. 인증 근거로 사용하지 않는다.
Worker는 요청 trace와 연결하고 시도별 span/link를 남긴다. baggage에 거래 원문/토큰/PII 금지.

참고: https://www.rfc-editor.org/rfc/rfc9068.html
https://www.rfc-editor.org/rfc/rfc9457.html
https://www.w3.org/TR/trace-context/

## 검증 경계의 구현

검증된 Principal을 Command actor로 변환하는 것은 inbound의 책임이다. Go struct/interface의
export 여부만으로 신뢰를 증명할 수 없으므로 미검증 header/body에서 actor를 구성하는 별도 경로를
허용하지 않는다. Worker는 영속 admission 입력과 현재 Guard를 사용한다.
middleware/로그/metrics/reverse proxy의 자동 header dump에서도 Authorization·cookie·grant를
제외한다. trace가 연결되더라도 인증 토큰을 Worker checkpoint에 복제하지 않는다.

## 멱등 재전송과 중계 오류 경계

semantic fingerprint는 대상 ID와 요청 의미를 고정하며 trace·서비스 토큰·JWT 만료 시각 같은
transport metadata를 제외한다. 동일 key 재전송에서 현재 registry/default를 재선택해 새 요청으로
판단하지 않는다. 현재 인증·접근 정책을 확인한 뒤 기존 key의 요청 일치/저장 결과를 판정하고,
새 admission에만 당시 version/default pin을 확정한다. 기존 pin을 현재 값으로 덮어쓰지 않는다.
정확한 정규화·보관/만료 정책은 context wire 설계에서 확정한다.

Core→Go 서비스 인증 실패와 Web 사용자의 인증 실패를 구분해 중계한다. 내부 서비스 credential
오류를 그대로 public 401로 전달해 브라우저 재로그인 루프를 만드는 것을 기본값으로 삼지 않는다.
내부→공개 오류 mapping과 trace 연결은 context API gate에서 확정하며 기존 ErrorResponse를 유지한다.

## 조회 계약 초안 상태

context ADR-074/조회 OpenAPI는 미채택 초안이다. [18번 문서](18-owner-query-contract-handover.md)에
Go 연결 순서와 권위 Member 상태·key 운영·archive/오류·DB 인계 gate를 둔다. Go에서 product wire를
다시 정의하거나 초안 숫자/credential을 runtime에 먼저 적용하지 않는다.
