# 신규 Normalization pin identity — Go 격리 검증

상태: **ADR-085 identity 검증의 격리 구현**. source consumer는 이 package의 oracle/경계/fuzz 테스트다.
runtime provider·legacy decoder·접수/조회·DB/HTTP에 연결하지 않았다. 지원 승인/원 출처를 만드는 실험이 아니다.
[수행 결과](../../engineering/IMPORT_PIN_IDENTITY_VERIFICATION.md)와 [전체 공급 단계](../../docs/design/import-pin-support-candidate.md)를 함께 읽는다.

## 책임과 입력/출력

```go
result, err := importpinidentity.Verify(rawVersionSetJSON)
// result.Normalizer / Reconstruction / Composite:
//     CanonicalJSON string — canonical UTF-8 bytes를 담은 값
//     SHA256 string        — 그 bytes의 lowercase SHA-256
```

설명용 호출 예시이며 실제 provider wiring은 아니다. Verify는 `TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1`의 신규 N/R-only 입력을 받는다.
원 string을 변경하거나 보관하지 않는다. 오류 시 Verification은 항상 zero value다. 결과는 계산 값이며 승인 capability가 아니다.
canonicalJSON을 원 Session의 VersionsJSON 대신 저장하지 않는다. 실제 공급 provider는 별도로 policy/Domain·terms·build/evidence/trust와 원 출처를 검증해야 한다.
함수가 legacy 입력을 자동 판별하거나 어느 hash 규칙을 적용할지 추측하지 않는다. 호출자는 신규 V1 적용 근거를 확보한 범위에서만 사용한다.

| 파일 | 책임 |
|---|---|
| identity.go | 정확 shape·version/hash text·정확 projection과 세 hash 비교. 불일치를 계산값으로 덮어쓰지 않음 |
| json.go | byte/Unicode/중복·depth 한도와 string/object-only parse. surrogate 치환 전 거절 |
| canonical.go | UTF-16 code unit key 순서·최소 escape·UTF-8 출력. number/array용 범용 JCS 아님 |
| oracle_test.go | [고정 Context snapshot](testdata/README.md)의 projection·text·hex·hash·동등/변형/거절 대조 |
| boundaries_test.go / canonical_test.go | byte/개수/scalar·malformed/type/Unicode와 private serializer의 고정 escape/정렬 검증 |
| fuzz_test.go | seed/생성 입력에 panic·부분 출력·잘못된 canonical JSON/hash가 없는지 검사 |

별도 하위 go.mod·base class·Port/DI·module.go를 만들지 않았다. code는 표준 library만 사용한다.
생산 `internal`이 experiments를 import하는 것은 기존 Architecture Test에서 금지한다. 검증한 알고리즘을 실제 소비자에 이식할 때 새 범위로 리뷰한다.

## 정확한 규칙과 자원 계약

정본은 [Versioning §2.2](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_VERSIONING.md#22-신규-import-normalization-pin-hash-규칙)이다.
root는 normalizer/reconstruction/versionSetHash 세 개다. component는 자기 hash만 제외하고, composite는 검증된 child hash를 포함한 두 component 전체를 사용한다.
unknown/missing/null/array/number/bool·중복 key·정규화/trim 보정·NFC/NFD 합성을 허용하지 않는다.
선언 hash의 lowercase 64자리 shape와 실제 값을 구분하며, child 비교를 통과하기 전에 composite 성공을 반환하지 않는다.

| 대상 | 상한/처리 |
|---|---|
| 입력 string | 32768 UTF-8 bytes. 초과는 parse 전 ErrLimit |
| container depth | root=1, object/array마다 +1, 최대 3. 전체 decode 전 scan |
| terms | nonempty, 최대 128개. parser는 모든 object를 128 entries 이내로 제한하며 나머지 object는 더 작은 정확 shape로 검증 |
| version·instrument key | 각각 1~200 Unicode scalar. 앞뒤 whitespace/control 거절, version의 current/latest 거절 |
| implementationDigest | nonempty exact text, 앞뒤 whitespace/control 거절. version의 200자 제한과 혼용하지 않으며 전체 32 KiB 예산을 적용 |
| 오류 | JSON/Unicode/duplicate/shape/limit/component·composite hash의 고정 Failure. raw pin·원 parser 오류 문자열 반환 없음 |

Go encoding/json은 잘못된 surrogate를 U+FFFD로 치환할 수 있으므로 사전 검사한다. 정상 U+FFFD와 올바른 surrogate pair는 허용한다.
slash·HTML 문자·U+2028/U+2029를 임의 escape하지 않는다. UTF-16 정렬과 UTF-8/rune 정렬의 차이는 고정 oracle과 전용 테스트로 확인한다.
이 파일 예산은 기존 [신규 공급 V1](../../docs/design/import-pin-supply-contract.md)의 값이다. legacy 읽기 허용 범위를 변경하는 한도가 아니다.
원문 한도가 곧 heap/동시 요청의 실측 상한이라는 뜻은 아니다. 실제 loader의 I/O/timeout·메모리/동시성 검증은 후속이다.

## 실행

Go 저장소 root에서 실행한다. DB 접속·별도 service가 필요하지 않다.

```text
go test -count=1 -cover ./experiments/importpinidentity
go test ./experiments/importpinidentity -run=^$ -fuzz=FuzzVerify -fuzztime=8s -parallel=2
go test -count=1 ./internal/architecture
```

고정 oracle의 정답은 실행 중 생성하지 않는다. 경계 test의 별도 builder는 제한한 ASCII key/value 형태에서 표준 encoding/json으로 유효한 한도 입력만 만든다.
일반 JCS 정답을 Go 구현 자신으로 생성하는 도구가 아니며, 고정 oracle은 원 bytes SHA까지 대조한다.
fuzzing은 해당 시간/환경에서의 관측이다. 실패 없음이 입력 전체·실제 provider/Compute/DB/운영 수용을 증명하지 않는다.
