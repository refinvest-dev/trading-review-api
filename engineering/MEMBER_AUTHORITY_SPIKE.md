# Member authority TLS 실험 보고서

대상은 [19번 설계](../docs/architecture/19-member-authority.md)와
[실험](../experiments/memberauthority/README.md)이다. context ADR-074는 계속 DRAFT다.

## 실제 경로

Go test→검증 CA를 가진 실제 TLS client→loopback httptest authority fixture 경로를 사용한다.
authority fixture는 synthetic token을 미리 정한 Expected 값에 매핑한다. JWT 서명·Core Member DB·
권위 철회/키 store는 구현하지 않는다. production cmd/internal·Go dependency·기존 DB migration을
변경하지 않으며 기존 source/history 장부의 NO_GO 판단도 유지한다.

## 검증 내용

- 각 request의 random checkId와 token SHA-256, sub/actor/iss/aud/scope/jti/exp/policy revision 결속.
- allow→inactive→allow 응답에서 prior decision을 재사용하지 않고 새 TLS 요청/nonce로 확인.
- 401/503 및 서비스 credential 교체·구 credential 철회에서 permit fallback 없음.
- redirect의 다른 trusted TLS server에 credential/body를 전달하지 않음. caller proxy를 제거함.
- untrusted TLS certificate·InsecureSkipVerify·URL userinfo/query/wrong scheme/path 거절.
- response header/body 한도, duplicate/case variant/unknown/null field·extra JSON·inactive identity 거절.
- caller cancel과 RPC budget, 협조적 fixture handler/요청 join·idle connection 정리.
- credential getter 실패와 transport 오류에 원문 token/key/URL/driver cause를 노출하지 않음.

서비스 credential 교체는 실제 opaque header 검증 fixture를 사용한다. signing key 발급/교체·Core의
Member/caller/kid/jti DB 철회는 모형 응답 전환으로도 구현 완료를 주장하지 않는다.

## 계약 대조와 source

Core `272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b`의 Member는 role만 있고 Member access state가 없다.
access token에 familyId가 없으며 LogoutService는 refresh family를 철회한다. 기존 코드의 Member
존재 확인이나 logout을 새 authority/즉시 위임 철회로 재해석하지 않았다.

context의 authority OpenAPI와 active/inactive/invalid schema fixture는 정적 검사로 대조한다.
Go에는 동일 JSON을 복사하며 별도 pin/hash를 기록한다. 이번 pin은 실험 fixture provenance이며
서비스 전체 context snapshot/version/crypto conformance를 뜻하지 않는다.

## 실제 결과

Go 1.27.3의 gofmt/build/vet는 통과했다. 로컬 `CGO_ENABLED=0 go test -p=1 -count=1 -timeout=3m -json ./...`는
기존 bootstrap의 TestAPIUsesRealDatabaseTransactionAndClosesPoolAfterShutdown이 listener 생성 중
Windows `invalid pointer address` 오류로 실패했다. 전체 167 pass event, 통과 말단 152개, skip 0개,
test 실패 1개와 package 실패 1개를 기록했다. 이 실행을 전체 성공으로 표시하지 않는다.
새 TLS package는 39 pass event(부모 4개 포함), 말단 35개를 전체 실행에서 모두 통과했다.
최초 대상 실행의 38 pass event와 추가 body-stall 검사를 구분하며 skip/자동 재시도로 실패를 숨기지 않았다.
로컬 race를 실행한 결과는 아니다. Linux 전체/race 결과는 PR의 실제 Actions와 별도로 대조한다.
Context 정적 검사는 두 초안 경로·서로 다른 service credential·no-store·active/inactive 및 4개 잘못된
schema fixture를 확인한다. shared JSON은 byte 일치하며 최종 Context commit/hash를 별도 pin으로 기록한다.

Linux PostgreSQL/race 결과는 이 PR Actions에서 확인한다. 로컬 일반 실행과 Windows race 제약을
구분한다. schema fixture 통과는 실제 authority/JWT/TLS 검증과 다른 항목이며 TLS 통신 성공도
Core issuer/정책의 신뢰성을 증명하지 않는다.

## 남은 조건

실제 Core auth의 MemberAccessState·control store/issuer·credential 배포·신뢰 key snapshot과 API 구현,
primary snapshot의 철회 commit 경합·backfill/migration·회원 탈퇴/기존 FK·Core proxy callback 부하,
서명과 origin session·키 교체/회수 운영·production Go 포팅·서비스 E2E는 미완료다.
허용 응답은 이후 Go owner/parent/삭제 Guard를 대신하지 않으며 이미 허용한 요청의 전역 철회를
보장하지 않는다. 실험을 승인되지 않은 runtime 인증이나 DB baseline 적용에 사용하지 않는다.
