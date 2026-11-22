# Import pin 설치·승인 정책 검토

작성일: 2026-11-22. 기준 Go main `da93cec36f662d4e0991791154e12e81725cd984`(provider PR #112 병합).
사용자의 재검토/정책 확정 요청에 따라 [ADR-0005](../docs/adr/0005-protected-import-pin-installation.md)와
[설치 정책](../docs/design/import-pin-installation-policy.md)을 확정했다. 이번 변경은 Markdown 문서만이다.

## 검토 결과

| 쟁점 | 확정/보완 |
|---|---|
| file trust | SHA 검사와 승인 권위 분리. artifact 밖 expected SHA·보호된 exact approval record·별도 actual build 대응 |
| report 처리 | runtime 원문 parser 대신 보호된 exact tuple 비교. report SHA만 비교/자기 승인 금지, 독립 report/리뷰 근거는 활성화 전 필요 |
| 파일 접근 | flat SHA filename·bounded entry/bytes·local regular file. root-bound open과 link/reparse/special file 거절·OS별 시험. 사전 Lstat만으로 TOCTOU 해결 주장 금지 |
| Schema/예산 | 승인 record V1 필수 필드·256 KiB/depth 4/16 binding·pin 기존 제한 고정. JSON Schema/decoder는 다음 구현 범위 |
| build 순환 | 최종 artifact와 승인 build를 비교. 공급 metadata를 자기 checksum 대상 binary에 embed하지 않음 |
| catalog | 선언한 지원 catalog 전체를 고정. 실제 최초 목록/새 product를 이번 기술 ADR에서 채택하지 않음 |
| 준비 실패 | 신규 Import 활성화 금지·부분 resolver/암묵 fallback 없음. 전역 readiness/기동은 별도 runtime 작업 |
| receipt/실행/회수 | 정상 receipt에 현재 공급을 요구하지 않음. 실행 지원/차단은 해당 계약, 파일 삭제만으로 기존 snapshot 회수 완료 선언 금지 |

검토 source는 Context `61f29035bbb1547af0be4a6d98a1f99f600d4828`의
[Create 정책](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)·
[Versioning §2.2](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_VERSIONING.md#22-신규-import-normalization-pin-hash-규칙),
Go ADR-0003/0004·공급 V1·release 신뢰·소비자 receipt 계약·33번 실제 구현 범위다.
정본의 hash/wire/retention·실제 지원 product/catalog는 변경하지 않았으므로 Context 변경/전파는 수행하지 않았다.

파일 경합 검토는 [Go 공식 os.Root 설명](https://go.dev/blog/osroot)과 [표준 API](https://pkg.go.dev/os#Root)를 확인했다.
root 안 symlink 허용·mount 제한과 별도 권한 전제를 확인했으며 정책의 모든 link 거절/불변 배포가 SDK 하나로 자동 보장된다고 해석하지 않았다.
기존 provider의 Open/Read/Close·유한 Context/협조적 I/O 계약을 유지한다.

## 실제 검사와 미실행

변경 Markdown 13개만 허용한 범위로 확인했다. 전체 Markdown 295개·상대 링크 2,210개,
변경 문서 상대 링크 517개·anchor 14개·고정 source 경로 12개/anchor 1개를 검사했다.
fence·공백·기존 사용자/환경 파일 20개의 hash·다른 저장소 상태 보존을 확인했다.
PR head CI는 해당 PR의 실제 결과를 따르며 로컬 ignored 검증 기록과 구분한다.
코드/Schema/fixture/의존성/env/DB/CI 설정을 변경하지 않는다. 새 installer·report generator/actual build 측정·파일 경합 테스트를 구현하거나 실행한 결과가 아니다.
Go runtime/PG·실제 release 승인·HTTP/Compute E2E·운영 준비도/회수 시험도 이번에는 수행하지 않는다.
기존 [provider 1312 pass](IMPORT_PIN_PROVIDER_VERIFICATION.md)는 해당 구현의 증거이며 새 installer의 수용 완료로 확대하지 않는다.

다음 코드 단위의 종료 조건은 IPI-A01~06 격리 수용이다. 실제 승인 공급/보호 설정·runtime/운영 활성화 조건은 별도로 남긴다.
