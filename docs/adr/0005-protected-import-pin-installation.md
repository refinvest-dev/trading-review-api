# ADR-0005 — 보호된 Import pin 공급·설치와 지원 승인

상태: **Go 기술 정책 채택(2026-11-22)**. 사용자 재검토·확정 요청에 따라 ADR-0003의 배포 공급과
[33번 provider](../architecture/33-import-pin-provider.md)의 외부 입력을 구체화했다.
정책 채택 자체가 구현/운영 완료 증거는 아니다. 후속 [local installer 격리 구현](../architecture/34-import-pin-installer.md)·[실제 IPI 검증](../../engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md)은 명시한 범위이며 실제 승인 release·운영 활성화는 남아 있다.
제품 정본 [ADR-085 적용](../design/import-pin-policy-adoption.md)과 [원 receipt 계약](../design/import-pin-consumer-contract.md)을 유지한다.

## 문제

현재 provider는 전체 artifact·Schema·hash·terms와 외부 build/report verifier를 검사하지만,
실제 artifact 경로·승인 설정을 공급하는 installer와 운영 근거는 없다.
파일에서 가져온 report SHA나 임의 actualBuilds 값을 다시 신뢰 입력으로 사용하면 자기 선언만 확인하게 된다.
provider 실패를 모든 기능의 기동 조건으로 만들면 원 receipt 복구와 무관한 업무도 가용성을 잃을 수 있다.

## 결정

| ID | 채택 정책 |
|---|---|
| IPI-P01 | artifact는 binary 밖의 불변 read-only 디렉터리에 SHA 기반 고정 파일명으로 공급한다. 자동 다운로드·압축 해제·동적 registry·hot reload는 도입하지 않는다 |
| IPI-P02 | expected release SHA·검토한 exact approval binding은 artifact와 별도의 보호된 배포 설정에서 받는다. `.env`는 경로/anchor 같은 설정 전달 수단이며 승인 근거가 아니다 |
| IPI-P03 | 승인 기록은 독립 실행/리뷰 근거에 의해 발행한다. runtime은 그 exact tuple만 비교하며 보고서 원문을 다운로드/실행/무제한 parse하지 않는다 |
| IPI-P04 | approved build와 실제 배포 build를 비교한다. source commit/semantic digest·test binary 성공으로 최종 배포 실행물의 지원을 대신하지 않는다 |
| IPI-P05 | catalog는 release가 선언한 지원 집합 전체를 고정한다. 거래소 전체 지원을 요구하지 않으며 실제 최초 product/instrument 목록은 이번 기술 정책에서 선택하지 않는다 |
| IPI-P06 | installer는 유한 deadline에서 전체 준비·검증·Close를 마친 뒤 한 resolver만 반환한다. 오류면 nil resolver이며 기존 snapshot/기능을 몰래 fallback하지 않는다 |
| IPI-P07 | 준비 실패는 신규 Import 활성화를 막는다. 현재 authority/Guard·읽기 metadata에 따른 정상 원 receipt replay와 이미 접수된 실행의 판정은 각각 유지한다 |
| IPI-P08 | 교체는 새 불변 묶음과 승인 설정을 함께 배포·재시작해 적용한다. 긴급 회수는 신규 접수/실행 차단과 drain/배포 조치로 확인하며 파일 삭제만으로 철회됐다고 보지 않는다 |

초기 installer는 **검증 가능한 local regular file**을 지원한다. 실제 적용 플랫폼은 Linux/Windows를 대상으로 검사한다.
단순 prefix 비교·Lstat 후 일반 Open만으로 경로 경합 방어를 충족했다고 보지 않는다.
열 때 root confinement을 유지하고 link/reparse·특수 파일·디렉터리 등을 거절한다.
host 관리자·mount 변경·기존 hard link를 통한 외부 수정까지 파일 API가 증명한다고 가정하지 않으며 배포 권한/불변 공급을 전제로 검증한다.
상세 파일/신뢰 입력·예산·수용 기준은 [설치 정책](../design/import-pin-installation-policy.md)을 따른다.

## 조립과 실패 경계

installer는 배포 파일을 받아 provider 입력으로 조립하는 코드다. OS 패키지 설치기나 별도 업무 Aggregate가 아니다.
기술 파일 접근과 업무 공급 의미를 분리하며 root → internal/composition → 자기 Adapter의 기존 경계를 유지한다.
bootstrap은 module root만 사용하고 Domain/Application은 env·파일·승인 SDK를 의존하지 않는다.
실제 소비자 없이 platform 파일 프레임워크·새 계층별 module.go·거대 registry Port를 만들지 않는다.

이 정책은 현재 API/Worker의 기술 readiness를 변경하거나 route/job을 활성화하지 않는다.
향후 해당 role이 신규 Import를 제공하도록 구성됐다면 공급 준비 실패를 정상 준비로 보고하지 않는다.
프로세스 종료/operation별 준비 상태의 구체 연결은 runtime 작업에서 정하며, 필수 공급이 없는 상태로 신규 접수를 허용할 수는 없다.
정상 receipt에 현재 provider/실행물 지원을 추가 조건으로 붙이거나 기존 저장값을 재승인하지 않는다.
이미 접수한 실행의 실제 지원·명시 차단·취소 의미는 해당 execution 계약을 따른다.

## 대안과 적용 순서

runtime의 보고서 원문 검증기를 먼저 만들면 별도 포맷·크기·참조·실행 권한이 추가된다.
초기는 보호된 exact approval record 비교를 채택하고, 보고서 생성/보관·리뷰는 배포 전 독립 경로가 맡는다.
report SHA만 allowlist로 비교하거나 candidate를 그대로 승인 record로 복사하는 경로는 채택하지 않는다.
새 서명/PKI·온라인 승인 서비스는 이번 범위에 추가하지 않는다.

다음 구현은 local installer·보호된 승인 기록 decoder·작은 verifier와 임시 디렉터리 기반 격리 수용으로 한정한다.
설정/env·기동/readiness/HTTP·실제 release 승인·DB/legacy/운영 인계는 별도 단위다.
실제 공급 근거는 활성화 전 충족할 조건이며 다른 기능의 격리 개발 전체를 중단하는 조건으로 확대하지 않는다.
