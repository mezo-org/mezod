import type { HardhatRuntimeEnvironment } from "hardhat/types"
import type { DeployFunction } from "hardhat-deploy/types"
import { saveDeploymentArtifact, waitForTransaction } from "../helpers/deploy-helpers"

const func: DeployFunction = async function (hre: HardhatRuntimeEnvironment) {
  const { deployments, getNamedAccounts, helpers } = hre
  const { execute, read, log } = deployments
  const { deployer } = await getNamedAccounts()

  const existingDeployment = await deployments.getOrNull("MezoBTC")
  const isValidDeployment = existingDeployment &&
    helpers.address.isValid(existingDeployment.address)

  if (isValidDeployment) {
    log(`Using MezoBTC at ${existingDeployment.address}`)
    return
  }

  const deployTx = await execute(
    "MezoBTCDeployer",
    { from: deployer, log: true },
    "deployToken",
  )

  await waitForTransaction(hre, deployTx.transactionHash, 12)

  const mezoBTCAddress = await read("MezoBTCDeployer", "token")

  log(`MezoBTC deployed at ${mezoBTCAddress}`)

  const deployment = await saveDeploymentArtifact(
    hre,
    "MezoBTC",
    mezoBTCAddress,
    deployTx.transactionHash,
    {
      log: true,
    },
  )

  if (hre.network.tags.verify) {
    await helpers.etherscan.verify(deployment, "contracts/MezoBTC.sol:MezoBTC")
  }
}

export default func

func.tags = ["MezoBTC"]
func.dependencies = ["MezoBTCDeployer"]
