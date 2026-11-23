# Member authority TLS transport spike

context ADR-074의 미채택 Member authority protocol에 대한 격리 실험이다. production API/Worker는
이 package를 import하지 않는다. Core implementation·JWT verifier·Member table을 추가하지 않는다.

Go의 표준 HTTPS transport로 trust/caller credential·nonce/hash/identity binding·제한된 reply·
cancellation·no-cache·redirect/proxy 차단을 확인한다. fixture token은 **synthetic-delegation-not-a-jwt**이며
서명 검증이나 signing key rotation 성공을 의미하지 않는다. Opaque service credential은 테스트에서
메모리로 생성하고 rotation을 검사한다. real credential·private key를 저장하지 않는다.

```sh
go test -count=1 -timeout=2m ./experiments/memberauthority/...
go test -race -count=1 -timeout=3m ./...
```

첫 명령의 TLS 실험은 DB가 필요 없다. 전체 검사는 기존 지침대로 loopback refinvest_integration URL과
TRADING_REVIEW_REQUIRE_DB=1을 사용한다. 고정 external server나 production data에 의존하지 않는다.
실행 결과와 한계는 [보고서](../../engineering/MEMBER_AUTHORITY_SPIKE.md), 포팅 규칙은
[19번 설계](../../docs/architecture/19-member-authority.md)를 따른다.

fixture는 context의 대응 JSON을 byte 그대로 복사하며 source revision/hash를 기록한다. Go 테스트가
sibling checkout을 읽거나 context를 runtime dependency로 import하지 않는다. 전체 계약 snapshot
전파 자동화가 구현됐다고 주장하지 않는다.

## 실제 서명 admission 후속

[ingress_test.go](ingress_test.go)는 메모리에서 생성한 RSA 키로 서명한 토큰을
[격리 gate](internal/ingress/gate.go)를 거쳐 기존 TLS client에 전달한다. 기존 shared synthetic fixture를
JWT fixture로 바꾸지 않으며 실제 Core issuer/DB 권위 상태는 구현하지 않는다.
`go test -count=1 ./experiments/memberauthority/...`로 두 범위를 함께 실행한다.
[후속 검증 기록](../../engineering/DELEGATION_SIGNATURE_SPIKE.md)을 참조한다.

## 실제 Core Kotlin 발급기 호환

[Kotlin interop test](kotlin_interop_test.go)는 별도 Core producer의 public test vector를 기존 격리 gate로 검증한다.
Core Application+RS256 signer가 생성한 큰 ID/4096 RSA/만료 경계와 signed negative case를 포함한다.
private key나 실제 credential은 없으며 기존 synthetic authority fixture를 바꾸지 않는다.
[실제 결과·재현/한계](../../engineering/KOTLIN_DELEGATION_INTEROP.md)와
[출처/hash](testdata/KOTLIN_ISSUER_SOURCE.json)를 따른다. Core issuer는 명시 준비까지이고 현재 authority/HTTP·Go production 검증기는 별도다.
