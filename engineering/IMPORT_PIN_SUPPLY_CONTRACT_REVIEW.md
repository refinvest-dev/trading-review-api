# Import pin 공급 payload·신뢰 계약 검토

기준일: 2026-11-21. 착수 Go main `e0edf30a0342d70f231faae1e1660023312b2292`, Context main `61f29035bbb1547af0be4a6d98a1f99f600d4828`,
Compute main `34dd189b458e379522014b68ef0a051e771b00d8`의 실제 source와 기존 설계를 대조했다.
ADR-085의 제품 의미를 바꾸지 않고 [payload V1](../docs/design/import-pin-supply-contract.md)·[release 신뢰/검증](../docs/design/import-pin-release-verification.md)을 고정했다.
Go #102의 조립 리팩터링은 착수 시 미병합이었다. 독립 작업으로 main에서 분기했으며 해당 PR의 코드/검증 기록을 포함하지 않는다.

## 고정한 사항

- 기존 manifest Schema/shape 예시를 유지하고 evidence·terms·release binding Schema를 추가했다. policy shape는 기존 Schema의 local ref로 사용한다.
- 원 bytes SHA와 pin JCS hash를 분리했다. report→evidence→manifest→release 결속으로 자기 hash/순환을 피한다.
- 파일 밖 expected release SHA·측정 build·독립 지원 report를 신뢰 입력으로 분리했다. 실제 공급/승인 운영은 미설치다.
- full terms catalog·positive plain decimal 원문·8-field Compute projection, profile/terms 참조 closure와 공유 ID/내용 일치를 고정했다.
- 파일/내부 pin byte·depth·개수·문자열·고유 artifact 합계 2 MiB 상한과 bounded read/Close 책임을 정했다.
- Python 도구/CI는 synthetic 계약 회귀 전용이다. Go provider/hasher를 구현하거나 production 승인기를 설치하지 않았다.

## source 대조

| 고정 source | 실제 확인 |
|---|---|
| [Context pin oracle](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/fixtures/trading-import-pins/normalization-pin-hash-v1.json) | 신규 fixture의 pin은 ASCII inputVersionSet과 exact 일치. 세 hash는 원 기대값을 유지 |
| [Compute DTO](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/api/schemas/trading_review_jobs.py) | actual terms 8개 field/alias. decimal은 string, precision은 integer |
| [Descriptor](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/model.py)·[실행 변환](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/application/normalization_execution.py) | envelope scope와 venue/product 기본값·actual descriptor 변환 비교 |
| [ScaledDecimal](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/decimal.py) | plain decimal source_lexeme/scale 보존. wire를 float로 변환하지 않음 |
| [Compute versions](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/trading_review/versions.py)·[bridge](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/src/refinvest/contracts/normalization/identity.py) | semantic digest와 실행 artifact SHA 구분, 단일 supported digest/terms 비교. 새 nested 세 hash 지원 승인으로 해석하지 않음 |

## 수행한 정적 검증

```powershell
python -B scripts/verify-import-pin-supply.py
python -B scripts/test-import-pin-supply.py
```

고정 예제는 profile 1개·artifact 4개·원문 합계 5005 bytes의 binding/Schema/세 hash/예상 wire 검사를 통과했다.
회귀 method 9개와 각 subtest의 정상/거절·경계 검사를 통과했다. 정확한 사례는 [fixture 지도](../scripts/testdata/import-pin-supply/README.md)를 따른다.
16개 profile/공유 snapshot·128개 catalog의 정상 입력과 비default evidence 누락/129개 catalog·동일 snapshotID의 다른 SHA 거절을 포함한다.
최종 리뷰에서 snapshot ID만 바꿔 같은 instrument/version에 다른 descriptor를 결속할 수 있는 경우를 추가 검토했다. release 전체의 instrument/version→8개 실제 필드 exact 일치를 강제하고, 서로 다른 snapshot ID를 사용한 충돌 거절도 회귀로 검증했다.
UTF-16 key 정렬·NFC/NFD 구분·LF/CRLF 원 bytes 변조도 검증했다.
Context oracle 전체의 정상 pin 6개·동등 표현 3개·거절 24개를 새 static checker에 교차 적용해 통과했다. Context의 Node `--check`와 독립 Python 검증(18개 projection-byte-hash·관계 3개)도 통과했다. source/vector는 재작성하지 않았다.
초기 staging 검사는 기존 manifest Schema 복사 누락으로 실패했고, 이를 보완한 검사에서는 release의 중첩 terms ref 때문에 depth 3이 정상 예제를 거절했다.
release depth를 실제 shape에 맞는 4로 수정하고 전체 정적 검사를 다시 통과했다. 초기 실패를 통과 결과로 포함하지 않는다.

Schema ref는 repository local registry만 사용하며 검증 중 원격 Schema를 내려받지 않는다.
fixture JSON은 `-text`로 관리하여 checkout 원 bytes를 고정한다. 기존 manifest Schema/예시·Context vector·Go runtime source/go.mod는 변경하지 않았다.
전체 Markdown 272개·상대 링크 1902개, 변경 문서의 상대 링크 398개·anchor 12개·고정 source path 17개를 검사했다. fence/공백·변경 25개 파일의 범위와 환경/사용자 파일 20개의 원 hash 보존을 확인했다. CI 결과는 PR의 정확 head에서 확인한다.

## 미실행·다음 종료 조건

실제 승인 manifest/evidence/전체 catalog, 측정 executable/image·지원 report 원문/승인자·배포 보호/회수 경로가 없다.
Python의 synthetic 외부 trust 입력은 그러한 운영 증거를 만들지 않는다. 실제 Compute jobs/consumer 왕복·Go provider/hasher·새 Store/SQL/migration·legacy DB inventory·E2E·부하/heap·운영 인계는 실행하지 않았다.
기존 Go 기술/PostgreSQL CI 성공은 이 새 업무 수용의 증거가 아니다.

다음은 실제 지원 후보/신뢰 공급 근거와 read-only legacy inventory 범위를 준비하고, [Origin/archive 수용 항목](../docs/design/import-pin-physical-storage.md#실행해야-할-수용-항목)을 포함해 격리 구현 범위를 선택하는 것이다.
일반 ‘다음 작업’만으로 runtime 연결/운영 승인으로 확대하지 않는다. 현재 receipt replay에 신규 release/terms/실행물 승인을 다시 요구하지 않는다.
