# Import pin local installer 격리 검증

작성일: 2026-11-22. 기준 main `a1d022691be9c46cb309d31fa58aabc1fd455547`(정책 PR #113 병합).
[34번 구현](../docs/architecture/34-import-pin-installer.md)에서 [IPI-A01~06](../docs/design/import-pin-installation-policy.md#다음-구현과-수용)을 적용했다.
실제 승인 공급/운영 수용·HTTP/Worker 활성화와 구분한다.

## 실제 검사

Windows·Go 1.27.3·CGO_ENABLED=0. DB 테스트는 loopback refinvest_integration의 test-only schema다.
Go pass는 test/subtest event 수이며 표의 실행 범위는 중복된다.

| 검사 | 결과 |
|---|---|
| 최종 패키지 직렬 전체 `go test -json -count=1 -p=1 -timeout=3m ./...` | 1371 pass, 실패/skip 0. 이 실행 안의 TradingRecord는 861 pass |
| Architecture | 31 pass, 실패/skip 0 |
| build·vet | 성공 |
| Linux amd64 `go test -c` | installer package 교차 컴파일 성공. 로컬 Linux 실행 결과가 아님 |
| 승인 record fuzz, 10초/2 worker | 247,261회 실행, panic/실패 없음. 전체 입력 공간 증명 아님 |
| 생성 Schema `--check` | 정본 다섯 Schema와 runtime 생성물 일치 |
| 기존 Python 공급 verifier/거절 회귀 | 기존 네 artifact 검사와 10개 회귀 성공 |

최종 변경 전 최초 관련 실행도 369 pass/실패·skip 0이었고, actual terms/Close 검증 보강 뒤 TradingRecord 859 pass였다.
이후 16 binding 정상 경계와 installer의 추가 승인 거절을 보강하여 위 최종 전체 실행으로 확인했다.
직전 최종 병렬 전체 실행은 **실패**했다. 1,369 pass, skip 0이며 기존 receiptstorage의
TestRetirementErrorCancellationAndPanicRollbackEveryWrite/cancel/cas가 Windows DB 접속 connectex invalid-pointer 오류로 실패했다.
해당 leaf와 parent의 fail event 및 package 실패를 합쳐 로그 Action=fail은 3개이며 독립 사례 세 개의 실패가 아니다.
실패 로그를 보존했고, 원 source가 변경되지 않은 해당 사례의 단독 재검사와 위 패키지 직렬 전체 검사가 성공했다.
installer/Import Create는 병렬 실행에서도 성공했다. 격리 성공을 Windows 간헐 접속 문제의 원인 규명/수정으로 해석하지 않는다.
PR head의 Linux/race/필수 PostgreSQL·정적 계약 CI는 해당 PR의 실제 결과를 확인한다.
전체 Go 219개 파일의 format 정합성과 tidy 무변경 검사를 통과했다.
Markdown 297개·상대 링크 2,246개, 변경 문서 링크 535개·anchor 12개·고정 source 경로 8개와
fence/공백·허용 변경 범위 34개 파일을 검사했다. 사용자/환경 파일 20개의 hash와 다른 저장소 상태를 보존했다.

## IPI별 증거와 한계

| ID | 실행/범위 |
|---|---|
| A01 | 임시 디렉터리의 exact record/외부 anchor/actual build → 한 resolver. 실제 PostgreSQL Native Create의 Session/Origin/archive/mapping·원 receipt 연결 |
| A02 | Windows 실제 junction의 root/ancestor/final component 거절·component 교체 경합, retained handle의 root 이름 교체와 기존 값 유지. Linux no-follow/FIFO·leaf 교체 source와 교차 컴파일은 확인했으며 실제 실행은 PR CI로 분리 |
| A03 | approval의 unknown/case/중복/escaped 중복/BOM/surrogate/trailing/literal version·byte/depth/17 count 거절, 16 binding 정상. profile/policy 중복·추가/미사용 승인 집합 거절 |
| A04 | 동일 report여도 policy/pin 원문/profile/terms/build가 다르면 거절. 동일 version의 priceTick과 관련 candidate SHA를 전부 재결속해도 원 approval과 다르면 거절 |
| A05 | 유한 deadline 요구·cancel·읽기/stream Close·directory Close 실패에 nil provider, 열린 stream/dir 정리 횟수 검증·안전한 오류. 협조적 취소와 OS I/O 선점 한계 구분 |
| A06 | 준비 Context 종료·파일/approval 교체·새 후보 실패 후에도 기존 snapshot 유지. 기존 Create와 known key replay가 파일을 다시 읽지 않음 |

Windows junction 시험은 symlink privilege에 의존하지 않는 test-only reparse fixture다. 모든 Windows reparse 종류·파일시스템/ACL 조합의 수용을 증명하지 않는다.
Linux source를 Windows에서 compile한 사실만으로 Linux open 경합 시험 성공이라고 기록하지 않는다.
native Close 오류의 임의 발생을 재현한 것은 아니며 private 파일 공급 seam에서 오류/취소 정리 경계를 주입해 검사했다.
메모리 peak·처리량·비협조적 blocking mount의 hard deadline을 측정/보장한 결과가 아니다.

## 보존과 미실행

기존 네 artifact Schema·고정 fixture/vector·Application/Store/Tx/SQL·env/runtime/CI 설정을 변경하지 않았다.
새 approval Schema는 Go 배포 파일 계약이며 Context public wire/제품 정책 변경이 아니다.
신규 의존성은 Windows SDK x/sys v0.41.0이며 [공식 source](https://github.com/golang/sys/tree/v0.41.0/windows)와
[Microsoft API](https://learn.microsoft.com/en-us/windows/win32/api/winternl/nf-winternl-ntcreatefile)를 확인했다.

실제 승인 catalog/report·최종 build 측정·승인 record 발행 권위/audit·ACL/mount/서비스 쓰기 권한 제거·회수/혼재 Compute 차단은 미검증이다.
config/env·startup/readiness/HTTP/Worker 연결·대상 DB history/migration·legacy decoder/proof·단일 writer 인계/restore·서비스 E2E도 미실행이다.
synthetic approval record를 실제 공급 승인이나 배포 준비 완료로 표시하지 않는다.
