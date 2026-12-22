# 모듈 내부 조립 이전·회귀 검증

최초 검토일: 2026-11-21. 아래 최초 실행은 당시 source의 기록이며 최신 main 통합은 후속 절을 따른다. 선행 main `e0edf30a0342d70f231faae1e1660023312b2292`와 [ADR-0004](../docs/adr/0004-explicit-module-composition.md)를 기준으로 한다.
정책 PR #101 병합을 확인한 뒤 기존 tradingrecord 조립만 동작 보존 리팩터링했다. 새 업무·HTTP/Worker·provider/DB 인계는 추가하지 않았다.

## 변경한 구조

| 위치 | 실제 책임 |
|---|---|
| [module.go](../internal/modules/tradingrecord/module.go) | Module/New·단건 Bind 공개 진입점. 내부 composition에 위임 |
| `account.go`·[book.go](../internal/modules/tradingrecord/book.go) | 기존 생성/목록 Options·메서드의 공개 표면, nil Module 검사·얇은 위임. Account는 이후 [account package](../internal/modules/tradingrecord/account/create.go)로 이동 |
| `importing.go` | 기존 Import 옵션/생성 진입점과 root ImportPinProfile 이름 유지. 이후 [importing package](../internal/modules/tradingrecord/importing/create.go)로 이동 |
| `composition/account.go`·[book.go](../internal/modules/tradingrecord/internal/composition/book.go) | 기능별 생성 Store·목록 Reader와 Application·ID/권위·Tx/오류 연결. Account 생성은 이후 같은 package로 이동 |
| `composition/importing.go` | 기존 pin codec·명시 provider callback·ID/권위·Tx/안전한 오류 연결. 이후 같은 package로 이동 |
| `composition/ownerquery.go` | 기존 실제 scope의 단건 Reader/Application binding. 이후 [ownerread package](../internal/modules/tradingrecord/ownerread/query.go)로 이동 |

기존 root의 operation별 wiring 5개를 제거하고 상세 연결은 내부 4개 파일로 묶었다. root는 module.go와 기능별 공개 표면 3개 파일이다.
각 기능의 Command/Query·Store/Reader와 Tx 함수는 합치지 않았다. 별도 DI 프레임워크·범용 Deps/Repository·다른 업무 모듈은 만들지 않았다.

## 공개 API와 profile 타입

기존 root의 생성/목록·Bind 메서드와 Options 필드/콜백을 유지한다. 기존 통합 테스트 호출 경로를 바꾸지 않고 컴파일/실행한다.
Import의 policy/원 pin·Native Origin·manifest/evidence/terms 원문은 [contract/importcreate.PinProfile/PinOrigin](../internal/modules/tradingrecord/contract/importcreate/create.go)에서 정의한다. root의 ImportPinProfile/ImportPinOrigin 이름은 alias로 유지하며 ReplayProbeTimeout을 포함한 Options/콜백은 최신 main과 같다.
내부 composition은 이 공개 contract를 사용하므로 root import·내부 타입의 공개 alias·동일 DTO 복제가 필요 없다.
새 HTTP DTO/정책 승인 타입이 아니다. exported 값/콜백이 실제 등록·지원 승인 증거가 되는 것은 아니며 trusted provider 요구도 유지한다.

보존 대상은 현재 소비자의 source 호출·필드/콜백과 업무 의미다. profile/Origin 정의 package 이동에 따른 reflection의 정의 타입명/PkgPath까지 동일하다고 주장하지 않는다.
현재 저장/codec·wire는 이 타입명을 식별자로 사용하지 않는다. 원 VersionSet JSON·정책 pin/hash·ID·mapping을 재작성하지 않는다.

## 보존한 동작과 검사

- Application/Domain·PostgreSQL Adapter/SQL·Port·bootstrap·Runner·ID allocator source는 변경하지 않는다.
- 조립 시 ID·권위·pin callback을 실행하지 않는다. 매 요청 권위와 Tx 밖 ID/pin 준비·최종 fence/원 replay를 유지한다.
- 각 실제 Tx callback에서 새 Store/Reader를 생성하며 기존 nil/종료/foreign scope 검사를 우회하지 않는다.
- Account/Book/Import의 서로 다른 오류 변환과 commit UNKNOWN·query 오류 의미를 하나의 공통 helper로 합치지 않는다.
- 생성/조회 grouping은 파일 배치다. 하나의 Tx·한 Service·거대한 capability로 합치는 뜻이 아니다.

[의존 검사](../internal/architecture/boundaries_test.go)에 root의 내부 구현 우회·내부 코드의 root 역참조·composition→bootstrap/외부 구현·adapter→composition 금지를 보완했다.
[새 사례](../internal/architecture/composition_test.go)는 15개 금지/11개 허용 경로를 구분하며 실제 production import walk와 기존 nested internal compiler 검사를 함께 유지한다.
이는 직접 import와 현재 compiler fixture 범위다. 모든 동적 호출/운영 환경·향후 build tag 전체가 검증됐다는 뜻은 아니다.

## 최초 실행 결과 — 2026-11-21

Windows Go 1.27.3·GOTOOLCHAIN=local·CGO_ENABLED=0의 결과다. test/subtest 수이며 suite를 더해 고유 시나리오 수로 해석하지 않는다.

| 검사 | 실제 결과 |
|---|---|
| 공개 API 형태 AST 대조 | exported 함수 7개·타입/Options 7개 일치. profile alias는 공유 struct 필드를 해석해 비교 |
| Application/architecture 초기 검사 | 통과. 내부 composition은 실제 소비자 통합 검증으로 연결 |
| API/Worker build·전체 vet | 통과 |
| 관련 필수 DB 회귀 | 19 package·580 test/subtest pass, 실패/skip 0 |
| 변경 전 main의 실패 사례 비교 | 소켓 2개·Account 손상 mapping 6개 test/subtest pass |
| 현재 코드 소켓 분리 검사 | 2개 pass, 실패/skip 0 |
| 전체 Go format·module tidy | Go 154개가 checkout LF/CRLF 정규화 뒤 format.Source와 일치. 임시 LF modfile의 tidy -diff 변화 없음 |
| 문서/공백·보존 | Markdown 269개·상대 링크 1864개. 변경 문서 링크 428개·anchor 10개·고정 source 62개와 보호 파일 20개 검사 |

최초 전체 로컬 suite는 **성공하지 않았다**. 853 test/subtest pass·4 fail event(실패 leaf 3개)·실패 package 2개·test skip 0이었다.
Account의 손상 mapping `/0`은 조립 호출 전 DB identity 확인에서 중단됐고, httpserver의 2개 테스트는 Windows `listen tcp`의 invalid pointer address 오류였다.
각 source는 수정하지 않았다. 비교 baseline/관련 suite·현재 소켓 분리 실행은 통과했지만 최초 전체 실패를 성공으로 소거하거나 정확한 OS/DB 원인이 확정됐다고 하지 않는다.
Linux 전체 race·필수 PostgreSQL 결과는 최종 PR head의 실제 CI로 별도 확인한다. Windows 로컬에서 race를 실행한 결과는 아니다.

원래 checkout의 raw gofmt 목록은 기존 CRLF를 변경 대상으로 표시했다. 전체 파일을 재작성하지 않고 읽기 전용 메모리 정규화로 형식을 검증했으며 Linux CI의 원문 gofmt 검사는 유지한다.
go.mod/go.sum과 환경 설정은 원 hash를 보존했다. fixture는 기존 loopback refinvest_integration의 무작위 소유 schema만 사용했고 credential은 출력/커밋하지 않았다.

실행 명령의 범위:

```text
go build ./cmd/...
go vet ./...
go test -p 1 -json -count=1 -timeout=3m ./...  # 최초 실패, 위에 별도 기록
go test -p 1 -json -count=1 -timeout=3m ./internal/modules/tradingrecord/... ./internal/bootstrap ./internal/platform/database ./internal/platform/identity ./internal/architecture
go mod tidy -diff -modfile <로컬 LF 임시 modfile>
```

실제 E2E/HTTP·승인 provider·운영 이관은 수행하지 않았다.

문서 현재 경로는 새 root/내부 composition에 연결하고, 과거 조사/검증 기록의 제거된 파일 링크는 전환 직전 고정 commit으로 보존한다.
고정된 과거 source permalink·당시 결과를 새 실행 성공으로 덮어쓰지 않는다. 사용자/환경 파일·다른 저장소 변경은 보존한다.

## 최신 main 통합 — 2026-11-22

기존 PR #102 head `646d1502c47719ec1897e01a960ff74e328e921f`에 #110이 병합된 main
`aabcd9ee7546a2c9237c6af42a0324b7f6adf916`을 일반 merge로 통합했다. 기존 branch 이력을 재작성하지 않는다.
직접 충돌한 Import 조립과 구현 현황을 해결하면서 최신 main의 Native 준비/저장/원 receipt·정책/검증 지도를 보존했다.

- root Options·함수 7개·타입 8개의 공개 source 형태를 최신 main과 AST 대조했다. Native profile/Origin의 공유 alias는 실제 필드를 해석해 비교했다.
- `ImportCreationOptions.ReplayProbeTimeout`과 Native Origin/archive 입력을 그대로 내부 조립에 전달한다.
- Import의 importCreationError/importPreparationError/importCreationTxError 세 함수는 최신 main의 원 source와 정확히 같다.
- 원 private 오류 분류 시험은 root에서 `composition/importing_test.go`(현재 [create_test.go](../internal/modules/tradingrecord/importing/create_test.go))로 이동했고 사례/기대값을 유지했다.
- 최신 main의 Application·Domain·Port·SQL/Adapter·bootstrap·Runner·ID·계약 oracle/공급 fixture·go.mod/go.sum은 변경하지 않았다. 공유 primitive profile/Origin 선언만 public contract에 배치했다.

이 대조는 함수/필드/콜백의 source 호환성과 보존한 동작의 회귀 검증이다. alias 이동의 reflection 타입명/PkgPath까지 같다는 보장은 아니다.
Command/Result·오류 registry·A fingerprint·원 namespace·저장 JSON/hash를 변경하지 않았다.

| 이번 실제 실행 | 결과 |
|---|---|
| 전체 Go suite, 필수 PostgreSQL | **1,226 test/subtest pass, fail/실제 test skip 0** |
| Import PostgreSQL / 내부 오류 경계 | 위 전체 suite에 66개 / 9개 포함. 중복 합산하지 않음 |
| architecture | 전체 suite 및 별도 실행에서 31개 pass |
| API/Worker build·전체 vet | 통과 |
| format / module tidy | Go 196개가 checkout 줄바꿈 정규화 후 format.Source와 일치. 임시 LF modfile의 tidy -diff 변화 없음 |
| 문서·허용 변경 | Markdown 289개·상대 링크 2,117개, 변경 링크 518개·anchor 11개·고정 source path 62개/source anchor 2개 검사 |
| 보존 | 사용자/환경 파일 20개 hash·다른 저장소의 branch/HEAD/기존 수정·추적 파일 보존 |

Windows Go 1.27.3·GOTOOLCHAIN=local·CGO_ENABLED=0에서 다음을 실행했다. DB는 loopback refinvest_integration의 고유 소유 schema만 사용했다.

```text
go test -json -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
go test -json -count=1 -timeout=3m ./...
go mod tidy -diff -modfile <로컬 LF 임시 modfile>
```

최초 2026-11-21 실행의 실패 기록은 위에 유지한다. 이번 전체 실행은 성공했으며 두 실행을 같은 source/환경의 결과로 합치지 않는다.
로컬 race·E2E·실제 승인 provider/HTTP/Worker·운영 DB 인계는 실행하지 않았다. Linux race·필수 PostgreSQL은 갱신한 PR head CI로 별도 확인한다.

## 남은 범위

이전한 것은 현재 존재하는 tradingrecord in-process 조립이다. Analysis/Workflow의 미구현 기능이나 HTTP route·Worker job을 선제 생성하지 않는다.
Native provenance 저장의 명시 격리 구현은 [#110 검증](IMPORT_NATIVE_ADMISSION_VERIFICATION.md)을 유지한다. 실제 authority·승인 provider/manifest·legacy DB·전체 writer·운영 인계 gate는 별도다.
