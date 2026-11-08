# Delegation Signature 검증 기록

상태: 격리 실험. 실제 RSA 서명 검증과 TLS authority client를 연결했으며 Core issuer·Member DB·production
auth/route를 구현한 것은 아니다. ADR-074 DRAFT·archive 보류·DB baseline NO_GO를 유지한다.

## 검증 경계

[새 테스트](../experiments/memberauthority/ingress_test.go)는 RSA-2048 키 두 개를 실행 중 메모리에서
생성해 compact JWT를 서명한다. private key와 실제 token은 파일/로그/fixture로 기록하지 않는다.
[Gate](../experiments/memberauthority/internal/ingress/gate.go)는 service credential→서명/profile/actor→
authority 요청 순서를 검증한다. 실제 HTTPS 통합 검사는 기존 Client.Check와 loopback TLS server를 쓴다.
authority 서버는 synthetic 결정 fixture이고 실제 Core 서명 재검증·Member DB/control store는 없다.

기존 shared `authority-cases.json`의 synthetic token과 `signatureValidationPerformed=false`는 그대로다.
그 fixture가 JWT 서명 증거가 된 것으로 수정하지 않는다. 새 signer는 Kotlin Core와의 interop 증거도 아니다.

## 확인 시나리오

- 실제 RSA 서명 토큰으로 TLS authority allow→fresh deny, 두 방향 service credential 혼용 거절.
- payload tamper/다른 private key/HMAC confusion/truncated·empty signature, none/HS256/type/kid/issuer/aud/actor/scope 오류.
- JSON duplicate/escaped duplicate/case variant/unknown header·claim/nested actor/extra JSON/null/invalid UTF-8/surrogate 거절.
- 큰 문자열 ID 보존·비정규/범위 밖 ID 거절, integer NumericDate·TTL/nbf/leeway/overflow·RPC 중 만료.
- key와 credential overlap→retire를 새 immutable snapshot으로 확인, caller slice와 RSA big.Int의 사후 변경 격리.
- authority deny/outage/binding 오류에서 identity 미반환, caller 권한 거절·Context 취소·zero value/잘못된 설정 거절.

key rotation 시험은 새 객체의 trust set 효과이며 secret manager/fleet reload/운영 회수의 성공 증거가 아니다.
기존 TLS transport의 header/body stall·redirect/proxy·신뢰 CA 검사는 함께 회귀 실행한다.

## 실행 결과

- Go 1.27.3 / Windows,CGO_ENABLED=0에서 gofmt·go build ./cmd/...·go vet ./... 통과.
- 대상 `go test -p=1 -count=1 -timeout=3m -json ./experiments/memberauthority/...`: 115 pass event,
  말단 106개 통과, test skip/fail 0. 이 중 신규 ingress 검사는 76 event/말단 71개다.
  테스트 없는 내부 package 2개는 Go JSON의 package-level skip이며 생략한 test와 구분했다.
- 전체 `TRADING_REVIEW_REQUIRE_DB=1 go test -p=1 -count=1 -timeout=3m -json ./...`는 실패했다.
  243 pass event/통과 말단 223개, test skip 0, test 실패 1개+package 실패 1개다.
  기존 `TestDrainWaitsForAcceptedHandlerBeforeReturning`의 server_test.go:69에서 loopback listener
  생성이 Windows invalid pointer address 오류로 실패했다. 원인은 확정하지 않았다. production/test를
  변경·skip하거나 전체 재실행으로 숨기지 않았다. private 환경에서 지정한 loopback refinvest_integration과
  기존 테스트의 임의 격리 schema만 사용했다. 이 실행은 race/E2E가 아니다.
- 새 실험은 DB를 사용하지 않는다. 전체 기존 suite가 실제 PostgreSQL을 사용한다.
- Markdown 링크/fence/공백과 git diff --check를 확인한다. Linux 전체 race는 이 PR Actions 결과로 별도 확인한다.
- 첫 대상 실행의 집계 helper는 테스트 없는 package skip 2개를 test skip으로 잘못 세어 실패 exit를 냈다.
  실제 go test exit=0·test failure=0이었고 JSON event를 재분류해 수정했다. 테스트를 skip하거나 재시도로 숨기지 않았다.

## 남은 검증

production JWT library/독립 보안 검토·HTTP header/trace/error adapter, 실제 Kotlin issuer와 primary DB authority,
철회 commit/Member lifecycle/backfill·키 운영/fleet reload·callback 부하·HTTP→Go→DB E2E는 미구현/미실행이다.
cmd/internal·go.mod/go.sum·migrations·현재 Core/Compute 계약을 바꾸지 않았다.
[20번 설계](../docs/architecture/20-delegation-ingress.md)와 [Core 인계 계획](CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)을 따른다.
