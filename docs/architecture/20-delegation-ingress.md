# 위임 서명과 Authority Admission

> **2026-11-23 정책 갱신:** Context ADR-086이 두 metadata 단건 GET의 보안·authority 정책을 채택했다.
> [현재 적용 지도](../design/owner-query-auth-policy.md)가 우선하며 아래 DRAFT/미채택 표기는 원 source·격리 실험 당시 기록이다.
> JWT 수명/크기와 authority binding은 확정됐고 요청 budget 수치·실험 자원 상한·실제 issuer/state·HTTP/운영 수용은 별도다.

상태: ADR-074 DRAFT의 **격리 검증**. production의 cmd/internal/config/route를 바꾸지 않는다.
정본은 context의 Owner Query/Member Authority/키 운영 초안이며 여기서는 Go 구현 후보만 검증한다.

## 책임과 호출 순서

기존 authority client는 Expected 값을 받지만 그 값의 서명을 검증하지 않는다. 새
[ingress gate](../../experiments/memberauthority/internal/ingress/gate.go)는 raw service credential과
compact delegation만 받아 아래 순서를 실행한다. 외부에서 claims/Expected를 받아 검증을 생략하는
별도 admission 메서드는 만들지 않았다.

```text
service credential -> 신뢰 registry에서 caller 확인
  -> 고정 RS256/type + issuer/kid별 공개키로 원 bytes 서명 검증
  -> subject/actor/audience/scope/시간 profile 확인
  -> 해당 caller의 read 허용 확인
  -> authority.Check(ctx, 검증 값) -> 응답 identity/시간 재확인
  -> Member identity 반환 (여기까지 격리 실험)
  -> TradingRecord owner/parent/삭제 Guard (production 연결은 후속)
```

Core→Go credential과 Go→Core credential을 분리하며 후자를 전자 대신 제시하면 거절한다.
모든 credential hash 후보를 순회하고 constant-time hash 비교를 사용한다. 인증되지 않은 caller나
invalid delegation은 authority network 호출을 만들지 않는다. 이 방식이 전체 요청 처리 시간까지
constant-time이라는 뜻은 아니다. owner나 role을 raw header/claim override로 받지 않는다.

Gate는 작은 함수 `CheckAuthority`를 주입받는다. 실제 TLS 테스트에서는 기존 Client.Check를 연결한다.
검증 전용 interface/impl 계층이나 production의 빈 security 패키지는 추가하지 않는다.

## 서명·파싱·시간

- compact token 4096-byte 상한, 정확한 세 segment와 canonical unpadded base64url를 검사한다.
- protected header는 alg/typ/kid 세 필드만 허용한다. none/HS256·jku/jwk/x5u/crit/b64를 거절한다.
- unverified iss/kid는 로컬 key lookup에만 쓴다. discovery/JWKS fetch/fallback을 하지 않는다.
- RSA PKCS#1 v1.5 + SHA-256으로 원 `encodedHeader.encodedPayload`를 검증한다. JSON을 다시
  직렬화한 bytes로 서명을 확인하지 않는다. cryptographic primitive는 Go 표준 라이브러리다.
- JSON member를 case-sensitive whitelist로 읽고 escaped duplicate까지 거절한다. header/claims/act의
  duplicate, unknown, extra JSON·invalid UTF-8·잘못된 string/null/type을 거절한다.
- sub는 canonical positive int64 string으로 유지한다. `9007199254740993`도 float64를 거치지 않는다.
- NumericDate는 positive integer int64이며 exponent/fraction/string/null을 받지 않는다. nbf=iat,
  0<TTL≤60, iat≤now+5, now<exp+5를 확인한다. overflow 경계도 시험한다.
- authority RPC 후에도 시간·Context를 확인한다. 이는 만료된 principal 반환을 막는 보수적인 실험 규칙이며
  Core snapshot의 철회 linearization을 바꾸거나 분산 Tx를 만드는 규칙이 아니다.

이 구현은 범위가 제한된 검증용 parser다. production JWT library 선정·strict parsing 설정·독립 보안
리뷰를 대신하지 않는다. HTTP duplicate header/body 제한, TLS termination, trace·error wire·동시성
admission은 구현하지 않았다. Gate의 입력은 이미 HTTP에서 추출한 두 문자열이다.

## 실험에서만 좁힌 조건

정본 초안의 최소 RSA 2048-bit보다 좁게 2048..4096-bit/E=65537을 지원한다. key 1..32개,
caller 1..64개·caller별 credential 1..2개, claims 정확히 아홉 필드와 act.sub만 허용한다.
control/replacement 문자가 있는 문자열도 거절한다. 이는 이 실험의 자원·파싱 제한이며 새 제품
계약을 채택한 것이 아니다. production 지원 범위는 context 검토에서 명시적으로 확정한다.

## Go 수명·복사·오류

생성 시 caller/credential 값을 복사하고 공개키의 big.Int도 깊게 복사한다. 호출자가 설정 slice/map이나
N을 나중에 바꿔도 기존 snapshot이 바뀌지 않는다. Gate는 생성 후 immutable이며 복수 요청이 공유한다.
rotation은 새 snapshot 생성 효과만 시험한다. 파일/secret reload·atomic swap·fleet ack는 구현하지 않았다.

Gate의 zero value는 사용할 수 없다. 공개 검증 메서드에서 거절한다. 반환 identity는 권한 lease가 아니며
장기 저장하거나 Worker에 JWT와 함께 전달하지 않는다. authority 허용을 resource Guard 대신 쓰지 않는다.

Context는 시작/외부 호출 전후에 확인하고 자체 goroutine을 만들지 않는다. 동기 RSA 검증이나 신뢰 clock
callback을 Context가 강제 중단하지는 못한다. production CPU admission/budget은 별도 부하 검증이 필요하다.
service/delegation/caller 거절, authority denied/unavailable을 구분하고 raw error/token/key/URL을 반환하지 않는다.

## 후속 구현

[검증 기록](../../engineering/DELEGATION_SIGNATURE_SPIKE.md)은 실제 RSA→TLS와 synthetic authority를
분리한다. [Core 작업 계획](../../engineering/CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)의 실제 issuer·권위
state/snapshot·전용 endpoint와 철회·부하 시험 후에만 production 연결을 진행한다. 실제 DB catalog/history
인계와 baseline NO_GO도 그대로 남아 있다.

## 실제 Kotlin issuer 후속

[Core Kotlin 호환 기록](../../engineering/KOTLIN_DELEGATION_INTEROP.md)에서 명시 준비한 실제 Core
issuer의 public vector와 새 artifact를 이 격리 gate에 통과시켰다. 큰 ID·2048/4096 RSA·만료 경계와
wrong profile/변조·duplicate·HS256을 검증했다. 앞선 자체 signer 실험과 실제 producer 증거를 구분한다.
Core authority/Bean·proxy/HTTP와 production Go JWT library/포팅·키 운영은 여전히 별도다.
