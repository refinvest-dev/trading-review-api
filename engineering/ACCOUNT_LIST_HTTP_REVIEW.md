# Account 목록 HTTP source 검토와 정책 채택 적용

기준일:2026-11-28. [Go 상세 검토](../docs/design/account-list-http-review.md)·[Context 후보](https://github.com/refinvest-dev/context/blob/222e908fa84dc429bb7500332c2b80bc07b475f5/docs/TRADING_REVIEW_ACCOUNT_LIST_HTTP_DRAFT.md)를 연결한다.
초기 source 표는 채택 전 검토 기록이다. 현재 ADR-087은 AL-P01~04가 명시 채택됐으며 [채택 정본](https://github.com/refinvest-dev/context/blob/fc4946de726c05eda362bdb21e41105a2cdc4158/docs/TRADING_REVIEW_ACCOUNT_LIST_POLICY.md)과 Go 설계에 적용했다. 정책 채택과 아래 source 구현/실제 수용을 구분한다.

| 기준 | 고정 source |
|---|---|
| 채택 전 Context 후보 | `222e908fa84dc429bb7500332c2b80bc07b475f5` |
| 채택 Context | `fc4946de726c05eda362bdb21e41105a2cdc4158` |
| 후보 이전 Context | `8f00652381ef3c81b9fd11b7e4e452c8f98c451c` |
| Go 조사 | `e4086b355df2cd8e29e5518c27b86645de3f491e` |
| Core 조사 | `5ed414e45c595c93078b465feaeccc9ac72695bc` |
| Web 조사 | `79b11966c37717f8683a124325f40a990cb28197` |

## 조사 결과

1. Go ListAccounts의 Query/Result·필수 authority 주입·Tx-bound Reader·동일 statement count/항목·삭제 제외는 기존 격리 구현이다.
2. 현재 Go ingress/authority Expected/response와 Core issuer/verifier는 단건 profile에 고정돼 있다. route 추가만으로 목록을 지원할 수 없다.
3. Core 목록은 legacy 경로·Int page/size·Long total이다. public shared page schema는 상한/format이 없으며 일부 오류도 빠져 있다.
4. 기존 Core 목록의 tombstone 미참여·framework query 해석과 Go 연결의 엄격한 입력/가시성 정책 사이에 의도된 호환성 차이가 있다.
5. 단건16KiB/object/depth/token 제한은 목록100개에 그대로 쓸 수 없다. 목록 cap2MiB·단건 상한 유지가 채택됐으며 별도 array/decoder/검증은 후속 구현한다.
6. Web src/tests의 검색에서 목록 전용 consumer를 찾지 못했다. snapshot 선언은 실제 사용/외부 소비자 부재·큰 정수 처리의 증거가 아니다.

채택 범위는 Account 목록 하나의 AL-P01~04다. 기존 audience 유지·목록 전용 scope/operation, query/가시성·응답/오류·상한을 확정했다. 별도 account-list audience는 채택하지 않았다. 이번 문서 적용에서 runtime/query/error/profile의 코드는 변경하지 않았다.
Go source/SQL/DDL·Core/Web·환경 파일은 이 문서 작업에서 수정하지 않는다.

## 검증 범위

변경 Markdown의 상대 링크/anchor·고정 commit/path·fence·공백/허용 변경 범위와 사용자/환경 파일 보존을 검사한다.
Context의 기존 단건/authority·Account/Book 정적 schema와 Markdown 검사, 채택 정본 SHA 기준 read-only contract impact plan을 별도로 기록한다.
이 검사는 새 목록 semantic/JWT/authority/HTTP·SQL/동시성·메모리/부하/실제 Main E2E가 아니다.
Go 문서 PR의 기존 build/vet/PostgreSQL/race CI도 새 목록 수용 증거가 아니다.

## 다음 gate

- AL-P01~04 채택은 완료됐다. public/internal schema와 authority scope·consumer/전파를 후속 반영한다. 채택을 재승인하지 않는다.
- Go/Core는 검증된 profile/identity·입력/DTO·명시 조립/수명 범위에서 구현한다.
- AL-A01~12의 실제 실행 범위별로 증적을 연결한다. 현재 모두 미실행이며 운영 인계와 구분한다.

후속 [wire/consumer 계약](../docs/design/account-list-wire-contract.md)은 정적으로 반영했다. 기존 in-process/정책/초기 source 기록과 실제 목록 profile/HTTP·AL-A01~12 미실행을 구분한다.
