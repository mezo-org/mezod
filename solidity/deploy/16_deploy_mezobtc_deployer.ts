
import { DeployFunction } from "hardhat-deploy/dist/types"
import { HardhatRuntimeEnvironment } from "hardhat/types"
import { deployWithSingletonFactory } from "../helpers/erc2470"

const func: DeployFunction = async (hre: HardhatRuntimeEnvironment) => {
  const { ethers, helpers, deployments } = hre
  const { log } = deployments
  const { deployer } = await helpers.signers.getNamedSigners()

  const existingDeployment = await deployments.getOrNull("MezoBTCDeployer")
  const isValidDeployment = existingDeployment &&
    helpers.address.isValid(existingDeployment.address)

  if (isValidDeployment) {
    log(`Using MezoBTCDeployer at ${existingDeployment.address}`)
  } else {
    log("Deploying the MezoBTCDeployer...")

    const deployTx = await deployWithSingletonFactory(
      hre,
      "MezoBTCDeployer",
      {
        contractName: "contracts/MezoBTCDeployer.sol:MezoBTCDeployer",
        from: deployer,
        salt: ethers.keccak256(
          // This salt is for the MezoBTCDeployer contract. The SALT constant
          // in MezoBTCDeployer is the salt for the mezoBTC token. The two
          // salts can be different, but they are the same for consistency.
          ethers.toUtf8Bytes("mezoBTC"),
        ),
        confirmations: 12,
      },
    )

    if (hre.network.tags.verify) {
      await helpers.etherscan.verify(deployTx.deployment)
    }
  }
}

export default func

func.tags = ["MezoBTCDeployer"]
